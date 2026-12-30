package localai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

// Chats keeps the UniSense-1 chats on this server, so every device the owner uses sees the same ones: one JSON
// file per chat, in a folder per user. The page owns the chat's shape; the server only needs its id and title.
type Chats struct {
	Dir      string
	Work     string // US-1's chat answers are logged here for Improve to review ("" = not logged)
	MiniWork string // the same for US-1 Mini's answers
	s        *Service        // the models that answer; set by Routes
	runs     map[string]*run // answers being written, by chat file
	mu       sync.Mutex
}

// ChatMeta is a chat as the list shows it; At is when it last changed, which tells other devices to reload it.
type ChatMeta struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	At    time.Time `json:"at"`
	Busy  bool      `json:"busy,omitempty"` // an answer is being written
}

var chatID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

const maxChat = 48 << 20 // attached images travel inside the chat as data: URLs

func (c *Chats) routes(mux *http.ServeMux, admin func(http.Handler) http.Handler) {
	mux.Handle("GET /api/localai/chats", admin(http.HandlerFunc(c.list)))
	mux.Handle("GET /api/localai/chats/{id}", admin(http.HandlerFunc(c.get)))
	mux.Handle("PUT /api/localai/chats/{id}", admin(http.HandlerFunc(c.put)))
	mux.Handle("DELETE /api/localai/chats/{id}", admin(http.HandlerFunc(c.del)))
}

func (c *Chats) dir(r *http.Request) string {
	return filepath.Join(c.Dir, fmt.Sprint(auth.FromContext(r.Context()).ID))
}

// file is the chat's path, or "" for an id that could reach outside the user's folder.
func (c *Chats) file(r *http.Request) string {
	id := r.PathValue("id")
	if !chatID.MatchString(id) {
		return ""
	}
	return filepath.Join(c.dir(r), id+".json")
}

func (c *Chats) list(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []ChatMeta{}
	ents, _ := os.ReadDir(c.dir(r))
	for _, e := range ents {
		if filepath.Ext(e.Name()) != ".json" {
			continue // a running answer's .run file, or a .tmp left by a crash
		}
		b, err := os.ReadFile(filepath.Join(c.dir(r), e.Name()))
		info, ierr := e.Info()
		var m ChatMeta
		if err != nil || ierr != nil || json.Unmarshal(b, &m) != nil {
			continue // a broken file
		}
		m.At, m.Busy = info.ModTime(), c.runs[filepath.Join(c.dir(r), e.Name())] != nil
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b ChatMeta) int { return b.At.Compare(a.At) }) // newest first
	httpx.JSON(w, 200, out)
}

func (c *Chats) get(w http.ResponseWriter, r *http.Request) {
	f := c.file(r)
	if f == "" {
		httpx.Error(w, 400, "bad chat id")
		return
	}
	c.mu.Lock()
	b, err := os.ReadFile(f)
	running := c.runs[f] != nil
	c.mu.Unlock()
	if err != nil {
		httpx.Error(w, 404, "no such chat (deleted on another device?)")
		return
	}
	var d chatDoc
	if !running && bytes.Contains(b, []byte(`"pending":true`)) && json.Unmarshal(b, &d) == nil && len(d.Msgs) > 0 {
		if m := &d.Msgs[len(d.Msgs)-1]; m.Pending { // nobody works on it any more: say so instead of letting the page wait
			m.Pending, m.Error = false, "This answer was interrupted."
			b, _ = json.Marshal(d)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

func (c *Chats) put(w http.ResponseWriter, r *http.Request) {
	f := c.file(r)
	if f == "" {
		httpx.Error(w, 400, "bad chat id")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxChat))
	if err != nil {
		httpx.Error(w, 413, "this chat is too big to save (over 48 MB): start a new one")
		return
	}
	var m struct {
		ID    string          `json:"id"`
		Title string          `json:"title"`
		Msgs  json.RawMessage `json:"msgs"`
	}
	if json.Unmarshal(b, &m) != nil || m.ID != r.PathValue("id") || len(m.Msgs) == 0 {
		httpx.Error(w, 400, "not a chat")
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.runs[f] != nil {
		httpx.Error(w, 409, "an answer is being written in this chat")
		return
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	tmp := f + ".tmp" // write then rename, so a crash never leaves half a chat
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	if err := os.Rename(tmp, f); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	info, _ := os.Stat(f)
	c.logAnswer(m.Msgs)
	httpx.JSON(w, 200, ChatMeta{ID: m.ID, Title: m.Title, At: info.ModTime()})
}

func (c *Chats) del(w http.ResponseWriter, r *http.Request) {
	f := c.file(r)
	if f == "" {
		httpx.Error(w, 400, "bad chat id")
		return
	}
	c.mu.Lock()
	if cur := c.runs[f]; cur != nil {
		cur.cancel(errDeleted)
	}
	err := os.Remove(f)
	c.mu.Unlock()
	if err != nil && !os.IsNotExist(err) {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(204)
}

// logAnswer records a chat's newest answer from either model (US-1 on the PC, or Mini in its own file) with the messages before it, once.
// The page saves after each finished reply, so the last message is the new answer.
func (c *Chats) logAnswer(raw json.RawMessage) {
	var msgs []struct{ Role, Content, By string }
	if json.Unmarshal(raw, &msgs) != nil || len(msgs) < 2 {
		return
	}
	last := msgs[len(msgs)-1]
	file := c.Work
	if last.By == "mini" {
		file = c.MiniWork
	}
	if file == "" || last.Role != "assistant" || (last.By != "pc" && last.By != "mini") || strings.TrimSpace(last.Content) == "" {
		return
	}
	var done []Sample
	if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &done) == nil {
		for _, s := range done {
			if s.Answer == last.Content {
				return // saved again (renamed, synced): logged already
			}
		}
	}
	var p strings.Builder
	for _, m := range msgs[max(0, len(msgs)-7) : len(msgs)-1] {
		who := map[string]string{"user": "Owner", "assistant": "US-1", "summary": "Summary of the earlier chat"}[m.Role]
		if who == "" {
			continue
		}
		fmt.Fprintf(&p, "%s: %s\n\n", who, clip(m.Content, 2000))
	}
	AddWork(file, Sample{Prompt: strings.TrimSpace(p.String()), Answer: last.Content})
}
