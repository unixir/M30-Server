package localai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"m30cloud/internal/httpx"
	"m30cloud/internal/usage"
)

// Chat answers are written here, not in the browser: a run asks the model, tries again when something breaks, and
// saves the answer in the chat. Pages only watch, so a locked phone, a lost network or a closed tab changes nothing.
// A small file next to the chat (<id>.run) lets a run start again after this server restarted.

type attach struct {
	Name string  `json:"name"`
	Text *string `json:"text,omitempty"`
	URL  string  `json:"url,omitempty"`
}

// chatMsg is one message as the page keeps it (type Msg in HomeAI.tsx).
type chatMsg struct {
	Role    string   `json:"role"` // user, assistant, or summary: stands for the N older messages it replaced
	Content string   `json:"content"`
	By      string   `json:"by,omitempty"`
	Attach  []attach `json:"attach,omitempty"`
	Think   string   `json:"think,omitempty"`
	ThinkS  int      `json:"thinkS,omitempty"`
	Stats   string   `json:"stats,omitempty"`
	Error   string   `json:"error,omitempty"`
	N       int      `json:"n,omitempty"`
	Sure    *int     `json:"sure,omitempty"`    // on an answer: how sure the model says it is, in %
	Web     *looked  `json:"web,omitempty"`     // on an answer: what was looked up for it
	Key     string   `json:"key,omitempty"`     // on an answer: the request that asked for it, so a repeated request is known
	Log     []string `json:"log,omitempty"`     // on an answer: what got in its way (waits, retries), with the time
	Pending bool     `json:"pending,omitempty"` // on an answer: still being written
}

type chatDoc struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Msgs  []chatMsg `json:"msgs"`
}

type job struct {
	Key     string    `json:"key"`
	By      string    `json:"by"` // pc or mini
	System  string    `json:"system"`
	Compact bool      `json:"compact"` // only shorten the chat, no answer
	Web     bool      `json:"web"`     // may search the web
	Think   bool      `json:"think"`   // reasons before it answers: better on hard tasks, several times slower
	Started time.Time `json:"started"`
	Next    []queued  `json:"next,omitempty"` // questions sent meanwhile, answered after this one
}

type queued struct {
	Key    string  `json:"key"`
	By     string  `json:"by"`
	System string  `json:"system"`
	Web    bool    `json:"web"`
	Think  bool    `json:"think"`
	Msg    chatMsg `json:"msg"`
}

type step struct {
	K  string `json:"k"` // compact, connect, check, search, read, think, write, rate
	T0 int64  `json:"t0"`
	T1 int64  `json:"t1,omitempty"`
}

type live struct {
	Pct   *int    `json:"pct,omitempty"`
	Read  int     `json:"read,omitempty"`
	Words int     `json:"words,omitempty"`
	Wrote int     `json:"wrote,omitempty"`
	TPS   float64 `json:"tps,omitempty"`
}

type run struct {
	job    job // Next is guarded by Chats.mu, the rest never changes
	cancel context.CancelCauseFunc

	mu             sync.Mutex
	changed        chan struct{} // closed and replaced at every change
	try            int
	content, think string
	steps          []step
	live           live
	note           string   // why it is waiting, for the owner
	log            []string // what happened so far
	web            *looked
	sure           *int
	next           []waiting // job.Next as the page shows it
	last           time.Time // when the model last sent something
	done           bool
}

type waiting struct {
	Key   string `json:"key"`
	Text  string `json:"text"`
	Files int    `json:"files,omitempty"`
}

const (
	keepMsgs   = 2    // compaction keeps the last question and answer word for word
	replyRoom  = 1500 // tokens kept free for the answer
	miniPrompt = 1200 // Mini reads ~12 tokens/s: it gets only the newest messages that fit this
	maxBroken  = 5    // answers that broke off in the middle before giving up
	compactAsk = "Summarize our conversation so far for your own memory: key facts, decisions, names, numbers, what each attached file or image contained, and any open questions. At most 250 words. Reply with the summary only."
)

var (
	errStop    = errors.New("stopped")
	errDeleted = errors.New("deleted")
	errLoop    = errors.New("Stopped: the model got stuck repeating itself, twice. Try a shorter, more direct question.")
	errEmpty   = errors.New("The model used its whole answer on thinking and wrote no reply, twice. Ask again, shorter and more direct.")
	errTooLong = errors.New("This chat or its files are too long for the model's memory. Start a new chat or attach less.")

	giveUp   = 24 * time.Hour   // how long a question waits for a model that is off
	silence  = 20 * time.Minute // nothing at all from the model for this long: ask again (a heat break takes up to 10)
	pauses   = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second}
	llamaWeb = &http.Client{Transport: &http.Transport{ // notices within about a minute that the PC is gone
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 15 * time.Second, Interval: 15 * time.Second, Count: 3}}).DialContext,
		MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second}}
)

// waitErr: worth trying again. note tells the owner now, past is for the log. broken: the answer had begun.
type waitErr struct {
	note   string
	past   string
	broken bool
}

func (e waitErr) Error() string { return e.note }

func (c *Chats) runRoutes(mux *http.ServeMux, admin func(http.Handler) http.Handler) {
	mux.Handle("POST /api/localai/chats/{id}/run", admin(http.HandlerFunc(c.start)))
	mux.Handle("GET /api/localai/chats/{id}/run", admin(http.HandlerFunc(c.watch)))
	mux.Handle("DELETE /api/localai/chats/{id}/run", admin(http.HandlerFunc(c.stop)))
	c.webRoutes(mux, admin)
	c.resume()
}

// Busy says whether an answer is being written, for the "finished" banner.
func (c *Chats) Busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.runs) > 0
}

func readChat(file string) (d chatDoc, err error) {
	b, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(b, &d)
	}
	return d, err
}

// writeFile writes then renames, so a crash never leaves half a file.
func writeFile(file string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".tmp", file)
}

func jobFile(file string) string { return strings.TrimSuffix(file, ".json") + ".run" }

// start takes a question (msg), an "answer that again" or a "compact". The page repeats it until it hears back;
// the key makes sure that it is answered once.
func (c *Chats) start(w http.ResponseWriter, r *http.Request) {
	f := c.file(r)
	var q struct {
		Key, Title, By, System     string
		Msg                        *chatMsg
		Again, Compact, Web, Think bool
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxChat))
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			httpx.Error(w, 413, "this message is too big (over 48 MB)")
		} else {
			httpx.Error(w, 400, "the message didn't arrive completely")
		}
		return
	}
	if f == "" || json.Unmarshal(b, &q) != nil || !chatID.MatchString(q.Key) || (q.By != "pc" && q.By != "mini") ||
		(q.Msg == nil && !q.Again && !q.Compact) || (q.Msg != nil && strings.TrimSpace(q.Msg.Content) == "" && len(q.Msg.Attach) == 0) {
		httpx.Error(w, 422, "not a chat message")
		return
	}
	if _, off := c.endpoint(q.By); off != "" {
		httpx.Error(w, 422, off)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := readChat(f)
	if err != nil && !(os.IsNotExist(err) && q.Msg != nil) {
		if os.IsNotExist(err) {
			httpx.Error(w, 404, "no such chat (deleted on another device?)")
		} else {
			httpx.Error(w, 500, err.Error())
		}
		return
	}
	cur := c.runs[f]
	known := slices.ContainsFunc(d.Msgs, func(m chatMsg) bool { return m.Key == q.Key }) ||
		cur != nil && (cur.job.Key == q.Key || slices.ContainsFunc(cur.job.Next, func(n queued) bool { return n.Key == q.Key }))
	if q.Msg != nil {
		q.Msg.Role, q.Msg.Key, q.Msg.Pending = "user", "", false
	}
	if !known && cur != nil { // an answer is being written: this question waits for its turn
		if q.Msg == nil {
			httpx.Error(w, 409, "the answer before this one is still being written")
			return
		}
		j := cur.job
		j.Next = append(slices.Clone(j.Next), queued{q.Key, q.By, q.System, q.Web, q.Think, *q.Msg})
		if err := writeFile(jobFile(f), j); err != nil {
			httpx.Error(w, 500, "couldn't save the message: "+err.Error())
			return
		}
		cur.queue(j.Next)
	} else if !known {
		j := job{Key: q.Key, By: q.By, System: q.System, Compact: q.Compact, Web: q.Web, Think: q.Think, Started: time.Now()}
		if q.Msg != nil {
			d.ID = r.PathValue("id")
			if d.Title == "" {
				d.Title = clip(q.Title, 200)
			}
			d.Msgs = append(d.Msgs, *q.Msg)
		} else if q.Again {
			for len(d.Msgs) > 0 && d.Msgs[len(d.Msgs)-1].Role == "assistant" {
				d.Msgs = d.Msgs[:len(d.Msgs)-1]
			}
			if len(d.Msgs) == 0 || d.Msgs[len(d.Msgs)-1].Role != "user" {
				httpx.Error(w, 422, "there is no question to answer again")
				return
			}
		}
		if !q.Compact {
			d.Msgs = append(d.Msgs, chatMsg{Role: "assistant", By: q.By, Key: q.Key, Pending: true})
		}
		if err = os.MkdirAll(filepath.Dir(f), 0o700); err == nil {
			if err = writeFile(jobFile(f), j); err == nil {
				err = writeFile(f, d)
			}
		}
		if err != nil {
			httpx.Error(w, 500, "couldn't save the message: "+err.Error())
			return
		}
		c.launch(f, d, j)
	}
	info, err := os.Stat(f)
	if err != nil {
		httpx.Error(w, 500, "couldn't save the message: "+err.Error())
		return
	}
	httpx.JSON(w, 200, ChatMeta{ID: d.ID, Title: d.Title, At: info.ModTime(), Busy: c.runs[f] != nil})
}

// launch starts working on a saved question. The caller holds c.mu.
func (c *Chats) launch(f string, d chatDoc, j job) {
	ctx, cancel := context.WithCancelCause(context.Background())
	r := &run{job: j, cancel: cancel, changed: make(chan struct{}), last: time.Now()}
	r.queue(j.Next)
	if c.runs == nil {
		c.runs = map[string]*run{}
	}
	c.runs[f] = r
	go c.work(ctx, f, d, r)
}

// queue replaces the waiting questions. The caller holds Chats.mu.
func (r *run) queue(l []queued) {
	r.job.Next = l
	r.set(func() {
		r.next = nil
		for _, n := range l {
			r.next = append(r.next, waiting{n.Key, clip(n.Msg.Content, 2000), len(n.Msg.Attach)})
		}
	})
}

// after is the job for the first waiting question.
func (j job) after() job {
	n := j.Next[0]
	return job{Key: n.Key, By: n.By, System: n.System, Web: n.Web, Think: n.Think, Started: time.Now(), Next: j.Next[1:]}
}

// advance saves the chat and starts on the next waiting question, if there is one. The caller holds c.mu.
// The chat is written first: resume sees from it how far this came.
func (c *Chats) advance(f string, d chatDoc, j job) error {
	if len(j.Next) == 0 {
		err := writeFile(f, d)
		_ = os.Remove(jobFile(f))
		delete(c.runs, f)
		return err
	}
	n := j.Next[0]
	d.Msgs = append(slices.Clone(d.Msgs), n.Msg, chatMsg{Role: "assistant", By: n.By, Key: n.Key, Pending: true})
	err := writeFile(f, d)
	if werr := writeFile(jobFile(f), j.after()); err == nil {
		err = werr
	}
	c.launch(f, d, j.after())
	return err
}

// resume goes on with the answers that a restart of this server interrupted.
func (c *Chats) resume() {
	c.mu.Lock()
	defer c.mu.Unlock()
	files, _ := filepath.Glob(filepath.Join(c.Dir, "*", "*.run"))
	for _, jf := range files {
		var j job
		b, err := os.ReadFile(jf)
		f := strings.TrimSuffix(jf, ".run") + ".json"
		d, cerr := readChat(f)
		if err != nil || json.Unmarshal(b, &j) != nil || cerr != nil || len(d.Msgs) == 0 {
			_ = os.Remove(jf) // never accepted: the page sends it again
			continue
		}
		end := d.Msgs[len(d.Msgs)-1]
		if end.Pending && end.Key != j.Key && len(j.Next) > 0 {
			j = j.after()
		}
		if end.Pending && end.Key == j.Key {
			log.Printf("localai: going on with an answer that a restart interrupted")
			c.launch(f, d, j)
			r := c.runs[f]
			r.set(func() { r.tell("The M30 restarted. I began this answer again.") })
		} else if err := c.advance(f, d, j); err != nil {
			log.Printf("localai: %v", err)
		}
	}
}

func (c *Chats) active(f string) *run {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.runs[f]
}

// stop ends the answer being written; the next waiting question then gets its turn. With ?key= it only takes
// that waiting question back.
func (c *Chats) stop(w http.ResponseWriter, r *http.Request) {
	cur := c.active(c.file(r))
	if key := r.URL.Query().Get("key"); key != "" && cur != nil && cur.job.Key != key {
		c.mu.Lock()
		defer c.mu.Unlock()
		left := slices.DeleteFunc(slices.Clone(cur.job.Next), func(n queued) bool { return n.Key == key })
		if f := c.file(r); c.runs[f] == cur && len(left) < len(cur.job.Next) {
			j := cur.job
			j.Next = left
			if err := writeFile(jobFile(f), j); err != nil {
				httpx.Error(w, 500, err.Error())
				return
			}
			cur.queue(left)
			w.WriteHeader(204)
			return
		}
		httpx.Error(w, 409, "this question isn't waiting any more")
		return
	}
	if cur != nil {
		cur.cancel(errStop)
		cur.wait(r.Context())
	}
	w.WriteHeader(204)
}

func (r *run) wait(ctx context.Context) {
	for {
		r.mu.Lock()
		done, ch := r.done, r.changed
		r.mu.Unlock()
		if done {
			return
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return
		}
	}
}

// watch streams a run to a page: everything so far first, then what is new. It says something at least every
// 10 seconds, so the page notices a dead connection and connects again.
func (c *Chats) watch(w http.ResponseWriter, q *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	send := func(v any) bool {
		b, _ := json.Marshal(v)
		_, err := fmt.Fprintf(w, "data: %s\n\n", b)
		return err == nil && http.NewResponseController(w).Flush() == nil
	}
	r := c.active(c.file(q))
	if r == nil {
		send(map[string]any{"done": true})
		return
	}
	try, nc, nt := -1, 0, 0
	for {
		r.mu.Lock()
		ch, reset := r.changed, r.try != try
		if reset {
			try, nc, nt = r.try, 0, 0
		}
		c, t := r.content[nc:], r.think[nt:]
		if n := len(r.steps); n > 0 && r.steps[n-1].K == "compact" {
			c, t = "", "" // the summary it writes for itself, not the answer
		}
		ev := map[string]any{"reset": reset, "c": c, "t": t, "steps": slices.Clone(r.steps), "live": r.live, "web": r.web, "note": r.note, "log": slices.Clone(r.log), "next": slices.Clone(r.next),
			"quiet": int(time.Since(r.last).Seconds()), "now": time.Now().UnixMilli(), "compact": r.job.Compact, "done": r.done}
		nc, nt = len(r.content), len(r.think)
		r.mu.Unlock()
		if !send(ev) || ev["done"] == true {
			return
		}
		select {
		case <-q.Context().Done():
			return
		case <-ch:
			time.Sleep(100 * time.Millisecond) // a few tokens at a time
		case <-time.After(10 * time.Second):
		}
	}
}

func (r *run) set(f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f()
	close(r.changed)
	r.changed = make(chan struct{})
}

// step closes the current step and starts k. Call it inside set.
func (r *run) step(k string) {
	now, n := time.Now().UnixMilli(), len(r.steps)
	if n > 0 {
		if r.steps[n-1].K == k && r.steps[n-1].T1 == 0 {
			return
		}
		if r.steps[n-1].T1 == 0 {
			r.steps[n-1].T1 = now
		}
	}
	if k != "" {
		r.steps = append(r.steps, step{K: k, T0: now})
	}
}

// endpoint is the model that By names; off says why it can't be used at all.
func (c *Chats) endpoint(by string) (e Endpoint, off string) {
	if by != "mini" {
		return Endpoint{Model, c.s.Upstream, ""}, ""
	}
	if c.s.Mini == "" {
		return e, "US-1 Mini isn't installed on this phone"
	}
	if c.s.Power != nil && !c.s.Power.On() {
		off = "US-1 Mini is switched off. Turn it on in Settings."
	}
	return Endpoint{MiniModel, c.s.Mini, c.s.MiniKey}, off
}

// work gets the answer, however long that takes, and saves it.
func (c *Chats) work(ctx context.Context, f string, d chatDoc, r *run) {
	base := d.Msgs
	if !r.job.Compact {
		base = d.Msgs[:len(d.Msgs)-1] // without the empty answer at the end
	}
	base, err := c.answer(ctx, f, d, base, r)
	d.Msgs = base
	if !r.job.Compact {
		r.mu.Lock()
		r.step("")
		m := chatMsg{Role: "assistant", By: r.job.By, Key: r.job.Key, Content: r.content, Think: r.think, ThinkS: secs(r.steps, "think"), Stats: r.stats(), Log: r.log, Sure: r.sure, Web: r.web}
		r.mu.Unlock()
		if errors.Is(err, errStop) {
			if err = nil; strings.TrimSpace(m.Content) == "" {
				err = errors.New("You stopped this answer.")
			}
		}
		if err != nil {
			m.Error = err.Error()
		}
		d.Msgs = append(slices.Clone(base), m)
	}
	c.mu.Lock()
	if context.Cause(ctx) == errDeleted {
		_ = os.Remove(jobFile(f))
		delete(c.runs, f)
	} else {
		if err == nil && ctx.Err() == nil && !r.job.Compact {
			raw, _ := json.Marshal(d.Msgs)
			c.logAnswer(raw)
		}
		if werr := c.advance(f, d, r.job); werr != nil {
			log.Printf("localai: couldn't save an answer: %v", werr)
		}
	}
	c.mu.Unlock()
	r.cancel(nil)
	r.set(func() {
		if r.done, r.note = true, ""; r.job.Compact && err != nil && err != errStop {
			r.note = "Couldn't compact: " + err.Error()
		}
	})
}

// answer returns the chat before the answer (shorter when it was compacted); the answer itself is in r.
func (c *Chats) answer(ctx context.Context, f string, d chatDoc, base []chatMsg, r *run) ([]chatMsg, error) {
	gentle := false // after a loop or an answer that was all thinking: once more without thinking
	force := r.job.Compact
	broken, waits := 0, 0
	var before *opinion // of the question, asked once
	for {
		err := func() error {
			e, off := c.endpoint(r.job.By)
			if off != "" {
				return waitErr{note: off + " Your answer then starts by itself.", past: "US-1 Mini was switched off. I waited for it."}
			}
			r.set(func() {
				r.try++
				r.content, r.think, r.steps, r.live, r.last = "", "", nil, live{}, time.Now()
				r.step("connect")
			})
			head := base
			var tail []chatMsg
			if !r.job.Compact {
				head, tail = base[:len(base)-1], base[len(base)-1:]
			}
			if (force || (r.job.By == "pc" && size(base)+replyRoom+maxFound*foundChars/3 > contextSize(ctx, e))) && len(head) > keepMsgs {
				r.set(func() { r.step("compact") })
				short, err := c.compact(ctx, e, head, r)
				if err != nil {
					return err
				}
				base, force = append(short, tail...), false
				c.mu.Lock() // saved at once: a restart doesn't have to do it again
				if context.Cause(ctx) == nil && !r.job.Compact {
					d.Msgs = append(slices.Clone(base), d.Msgs[len(d.Msgs)-1])
					_ = writeFile(f, d)
				}
				c.mu.Unlock()
				r.set(func() {
					r.content, r.think, r.live = "", "", live{}
					r.try++
					r.step("connect")
					r.tell("The chat was full: older messages were shortened to a summary.")
				})
			}
			if r.job.Compact {
				return nil
			}
			msgs := base
			if r.job.By == "mini" {
				msgs = recent(msgs, miniPrompt)
			}
			if r.job.By == "mini" { // too slow to ask it three times
				return c.stream(ctx, e, request(e, r.job.System, msgs, gentle), r, true)
			}
			system := strings.TrimSpace("Today is " + today() + ". " + r.job.System)
			if before == nil {
				r.set(func() { r.step("check") })
				if o, err := c.judge(ctx, e, system, msgs, checkAsk); err == nil {
					before = &o
				}
				r.set(func() { r.last = time.Now() })
			}
			if before != nil && (before.Sure < sureEnough || before.Recent) {
				c.search(ctx, r, before.Queries)
			}
			for {
				ask := msgs
				if r.web != nil && len(r.web.Sources) > 0 {
					ask = r.web.with(msgs)
				}
				body := request(e, system, ask, gentle)
				if r.job.Think && !gentle {
					body["chat_template_kwargs"] = map[string]any{"enable_thinking": true}
					body["presence_penalty"] = 0 // the setting the hard tasks were tested with
					body["max_tokens"] = 16000 // endless thinking ends here and is asked again without
				}
				if err := c.stream(ctx, e, body, r, true); err != nil {
					return err
				}
				r.set(func() { r.step("rate") })
				o, err := c.judge(ctx, e, system, append(slices.Clone(ask), chatMsg{Role: "assistant", Content: r.content}), rateAsk)
				if err != nil {
					return nil // the answer is there, only its rating is missing
				}
				r.set(func() { r.sure, r.last = &o.Sure, time.Now() })
				if o.Sure >= sureEnough || !c.search(ctx, r, o.Queries) {
					return nil
				}
				r.set(func() {
					r.try++
					r.content, r.think, r.live, r.sure = "", "", live{}, nil
					r.tell("It wasn't sure of its first answer, so it searched the web and answered again.")
					r.step("connect")
				})
			}
		}()
		if cause := context.Cause(ctx); cause != nil {
			return base, cause
		}
		var we waitErr
		switch {
		case errors.As(err, &we):
			if we.broken {
				broken++
			}
			if broken >= maxBroken || time.Since(r.job.Started) > giveUp {
				return base, fmt.Errorf("%s I tried %d times.", we.note, r.try)
			}
			r.set(func() { r.note = we.note; r.tell(we.past) })
			select {
			case <-time.After(pauses[min(waits, len(pauses)-1)]):
			case <-ctx.Done():
				return base, context.Cause(ctx)
			}
			waits++
			continue
		case errors.Is(err, errLoop) || errors.Is(err, errEmpty):
			if !gentle {
				gentle = true
				why := "It got stuck repeating itself. I asked again, without long thinking."
				if errors.Is(err, errEmpty) {
					why = "It only thought and wrote no answer. I asked again, without long thinking."
				}
				r.set(func() { r.tell(why) })
				continue
			}
		case errors.Is(err, errTooLong) && !force && len(base) > keepMsgs+1:
			force = true
			if r.job.By == "pc" && !tried(base) {
				continue
			}
		}
		return base, err
	}
}

// search looks the queries up, once per answer, if the owner allows it. It says whether that brought anything.
func (c *Chats) search(ctx context.Context, r *run, queries []string) bool {
	if !r.job.Web || r.web != nil || len(queries) == 0 {
		return false
	}
	r.set(func() { r.step("search"); r.web = &looked{Queries: queries} })
	l, err := c.lookUp(ctx, queries)
	r.set(func() {
		r.last = time.Now()
		r.web = &l
		if err != nil {
			r.tell("The web search didn't help: " + err.Error() + ".")
		}
	})
	return err == nil
}

// tell adds to the log what happened, once in a row. Call it inside set.
func (r *run) tell(s string) {
	if n := len(r.log); n > 0 && strings.HasSuffix(r.log[n-1], s) || n >= 50 {
		return
	}
	r.log = append(r.log, time.Now().Format("15:04")+" "+s)
}

// tried: this chat was compacted as far as it goes.
func tried(base []chatMsg) bool { return base[0].Role == "summary" && len(base) <= keepMsgs+2 }

// compact replaces all but the last keepMsgs messages with a summary the model writes.
func (c *Chats) compact(ctx context.Context, e Endpoint, msgs []chatMsg, r *run) ([]chatMsg, error) {
	old := msgs[:len(msgs)-keepMsgs]
	body := request(e, "", append(slices.Clone(old), chatMsg{Role: "user", Content: compactAsk}), true)
	body["max_tokens"] = 700
	if err := c.stream(ctx, e, body, r, false); err != nil {
		return nil, err
	}
	n := 0
	for _, m := range old {
		if m.Role == "summary" {
			n += m.N
		} else {
			n++
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]chatMsg{{Role: "summary", Content: strings.TrimSpace(r.content), N: n}}, msgs[len(msgs)-keepMsgs:]...), nil
}

func request(e Endpoint, system string, msgs []chatMsg, gentle bool) map[string]any {
	body := map[string]any{"stream": true, "return_progress": true, "timings_per_token": true}
	if e.Name == MiniModel { // measured on the phone, see Endpoint.Ask
		body["max_tokens"], body["temperature"], body["top_p"], body["top_k"], body["presence_penalty"], body["dry_multiplier"] = 2000, 0.3, 0.8, 20, 0.3, 0.5
	}
	if e.Name == MiniModel || gentle {
		body["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
		body["dry_multiplier"] = 0.5
	}
	out := []map[string]any{}
	for _, m := range msgs {
		if m.Role == "summary" { // one system message at the start: some chat templates refuse a second one
			system = strings.TrimSpace(system + "\n\nSummary of the earlier part of this conversation (older messages were compacted):\n" + m.Content)
			continue
		}
		if m.Role == "assistant" && strings.TrimSpace(m.Content) == "" {
			continue // one that failed
		}
		out = append(out, map[string]any{"role": m.Role, "content": wire(m)})
	}
	if system != "" {
		out = append([]map[string]any{{"role": "system", "content": system}}, out...)
	}
	body["messages"] = out
	return body
}

// wire is what the model gets for one message: file texts first, then what was typed; images as picture parts.
func wire(m chatMsg) any {
	var parts []string
	var imgs []any
	for _, a := range m.Attach {
		if a.Text != nil {
			parts = append(parts, fmt.Sprintf("File: %s\n```\n%s\n```", a.Name, *a.Text))
		}
		if a.URL != "" {
			imgs = append(imgs, map[string]any{"type": "image_url", "image_url": map[string]string{"url": a.URL}})
		}
	}
	if m.Content != "" {
		parts = append(parts, m.Content)
	}
	text := strings.Join(parts, "\n\n")
	if imgs == nil {
		return text
	}
	return append([]any{map[string]any{"type": "text", "text": text}}, imgs...)
}

// size is about how many tokens the messages take: 3.5 characters each, a picture about 700.
func size(msgs []chatMsg) (n int) {
	for _, m := range msgs {
		chars := utf8.RuneCountInString(m.Content)
		for _, a := range m.Attach {
			chars += 40
			if a.Text != nil {
				chars += utf8.RuneCountInString(*a.Text)
			}
			if a.URL != "" {
				n += 700
			}
		}
		n += chars*10/35 + 8
	}
	return n
}

func recent(msgs []chatMsg, budget int) []chatMsg {
	i := len(msgs) - 1
	for n := size(msgs[i:]); i > 0; i-- {
		if n += size(msgs[i-1 : i]); n > budget {
			break
		}
	}
	return msgs[max(i, 0):]
}

func contextSize(ctx context.Context, e Endpoint) int {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var p struct {
		S struct {
			N int `json:"n_ctx"`
		} `json:"default_generation_settings"`
	}
	if res, err := e.do(ctx, "GET", "/props", nil); err == nil {
		defer res.Body.Close()
		_ = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&p)
	}
	if p.S.N == 0 {
		return 8192
	}
	return p.S.N
}

func (e Endpoint) do(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(e.Base, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	if e.Key != "" {
		r.Header.Set("Authorization", "Bearer "+e.Key)
	}
	return llamaWeb.Do(r)
}

// looping: the end of the text is the same line over and over; a model stuck like that never finishes by itself.
func looping(s string) bool {
	var l []string
	for _, x := range strings.Split(s[max(0, len(s)-1500):], "\n") {
		if x = strings.TrimSpace(x); x != "" {
			l = append(l, x)
		}
	}
	return len(l) >= 8 && len(slices.Compact(slices.Clone(l[len(l)-8:]))) == 1
}

// stream asks the model and collects what it sends in r. steps: show reading, thinking and writing as it happens.
func (c *Chats) stream(ctx context.Context, e Endpoint, body map[string]any, r *run, steps bool) error {
	where := c.s.PC
	if e.Name == MiniModel {
		where = "US-1 Mini on this phone"
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	quiet := time.AfterFunc(silence, cancel)
	defer quiet.Stop()
	b, _ := json.Marshal(body)
	res, err := e.do(ctx, "POST", "/v1/chat/completions", b)
	if err != nil {
		if e.Name == MiniModel {
			return waitErr{note: "US-1 Mini isn't running right now. Your answer starts by itself as soon as it's back.", past: "US-1 Mini wasn't running. I waited for it."}
		}
		return waitErr{note: "Can't reach " + where + " right now. Is it on, with UniSense-1 started? Your answer starts by itself as soon as it's back.", past: "Couldn't reach " + where + ". I waited until it was back."}
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
		return refused(res.StatusCode, string(b), false)
	}
	var in, out int
	defer func() {
		if in+out > 0 {
			usage.Add(e.Name, in, out)
		}
	}()
	rd := bufio.NewReaderSize(res.Body, 64<<10)
	began, ended, cut := false, false, false
	for !ended {
		line, err := rd.ReadString('\n')
		if err != nil {
			return waitErr{note: "The connection to " + where + " broke. Trying again.", past: "The connection to " + where + " broke. I tried again.", broken: began}
		}
		quiet.Reset(silence)
		data, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "data: ")
		if !ok {
			continue
		}
		if data == "[DONE]" {
			break
		}
		var ev struct {
			Error   json.RawMessage `json:"error"`
			Choices []struct {
				Finish string `json:"finish_reason"`
				Delta  struct {
					Content string `json:"content"`
					Think   string `json:"reasoning_content"`
				} `json:"delta"`
			} `json:"choices"`
			Timings *struct {
				In  int     `json:"prompt_n"`
				Out int     `json:"predicted_n"`
				TPS float64 `json:"predicted_per_second"`
			} `json:"timings"`
			Progress *struct{ Total, Cache, Processed int } `json:"prompt_progress"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		if len(ev.Error) > 0 && string(ev.Error) != "null" {
			return refused(500, string(ev.Error), began)
		}
		loop := false
		r.set(func() {
			if w := time.Since(r.last).Round(time.Second); w > 45*time.Second {
				r.tell(fmt.Sprintf("Waited %s: the model was busy or cooling down.", w))
			}
			r.last, r.note = time.Now(), ""
			if steps && !began {
				r.step("read")
			}
			if p := ev.Progress; p != nil {
				pct := 100
				if p.Total > p.Cache {
					pct = (p.Processed - p.Cache) * 100 / (p.Total - p.Cache)
				}
				r.live.Pct = &pct
			}
			if t := ev.Timings; t != nil {
				in, out = max(in, t.In), max(out, t.Out)
				r.live.Read, r.live.Wrote, r.live.TPS = in, out, t.TPS
			}
			for _, ch := range ev.Choices {
				if ch.Finish != "" {
					ended, cut = true, ch.Finish == "length"
				}
				if ch.Delta.Think != "" {
					began = true
					r.think += ch.Delta.Think
					r.live.Words += len(strings.Fields(ch.Delta.Think))
					if steps {
						r.step("think")
					}
				}
				if ch.Delta.Content != "" {
					began = true
					r.content += ch.Delta.Content
					if steps {
						r.step("write")
					}
				}
			}
			if loop = looping(r.content); r.content == "" {
				loop = looping(r.think)
			}
		})
		if loop {
			return errLoop
		}
	}
	// The last numbers may follow the end of the text; without them the answer is still complete.
	r.mu.Lock()
	empty := strings.TrimSpace(r.content) == ""
	r.mu.Unlock()
	if empty {
		return errEmpty
	}
	if cut && steps {
		return errors.New("The answer reached the length limit here. Write \"continue\" to get the rest.")
	}
	return nil
}

// refused sorts what the model's server said instead of an answer.
func refused(status int, body string, began bool) error {
	low := strings.ToLower(body)
	switch {
	case strings.Contains(low, "exceed_context_size") || strings.Contains(low, "context size"):
		return errTooLong
	case status == 503 || strings.Contains(low, "loading model"):
		return waitErr{note: "The model is still loading. Your answer starts by itself when it's ready.", past: "The model was still loading. I waited for it."}
	case strings.Contains(low, "image input is not supported"): // a 500, but trying again can't help
		return errors.New("This model can't read pictures. Send the message without the picture, or pick another model.")
	case status >= 500 || status == 429 || status == 408:
		return waitErr{note: "The model had a problem. Trying again.", past: "The model had a problem. I tried again.", broken: true}
	}
	var e struct{ Error struct{ Message string } }
	_ = json.Unmarshal([]byte(body), &e)
	if e.Error.Message == "" {
		e.Error.Message = fmt.Sprintf("error %d", status)
	}
	return errors.New("The model refused this message: " + clip(e.Error.Message, 300))
}

func secs(steps []step, k string) (s int) {
	for _, x := range steps {
		if x.K == k && x.T1 > 0 {
			s += int((x.T1 - x.T0 + 500) / 1000)
			s = max(s, 1)
		}
	}
	return s
}

// stats is the line kept under an answer, e.g. "Read 1433 tokens in 14s · thought for 23s · wrote 350 tokens at 9.1 tokens/s · 52s in all".
func (r *run) stats() string {
	var p []string
	if s := secs(r.steps, "read"); s > 0 && r.live.Read > 0 {
		p = append(p, fmt.Sprintf("read %d tokens in %ds", r.live.Read, s))
	}
	if s := secs(r.steps, "think"); s > 0 {
		p = append(p, fmt.Sprintf("thought for %ds", s))
	}
	if r.live.Wrote > 0 {
		p = append(p, fmt.Sprintf("wrote %d tokens at %.1f tokens/s", r.live.Wrote, r.live.TPS))
	}
	if len(p) == 0 {
		return ""
	}
	p = append(p, fmt.Sprintf("%s in all", time.Since(r.job.Started).Round(time.Second)))
	s := strings.Join(p, " · ")
	return strings.ToUpper(s[:1]) + s[1:]
}
