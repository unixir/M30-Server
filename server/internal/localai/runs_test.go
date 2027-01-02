package localai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"m30cloud/internal/auth"
)

// fake is a model server whose answers the test writes, one function per request (the last one repeats).
type fake struct {
	*httptest.Server
	mu   sync.Mutex
	n    int
	asks []string // request bodies
	ctx  int
	says []string // opinions, the last one repeats; none = sure
}

func newFake(t *testing.T, ctx int, answers ...func(w http.ResponseWriter, r *http.Request)) *fake {
	f := &fake{ctx: ctx}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/props" {
			fmt.Fprintf(w, `{"default_generation_settings":{"n_ctx":%d}}`, f.ctx)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), `"response_format"`) {
			f.mu.Lock()
			o := `{"sure":90,"recent":false,"queries":["x"]}`
			if len(f.says) > 0 {
				if o = f.says[0]; len(f.says) > 1 {
					f.says = f.says[1:]
				}
			}
			f.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": o}}}})
			_, _ = w.Write(b)
			return
		}
		f.mu.Lock()
		f.asks = append(f.asks, string(b))
		a := answers[min(f.n, len(answers)-1)]
		f.n++
		f.mu.Unlock()
		a(w, r)
	}))
	t.Cleanup(func() { f.CloseClientConnections(); f.Close() })
	return f
}

func (f *fake) asked() []string { f.mu.Lock(); defer f.mu.Unlock(); return f.asks }

func say(parts ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		for _, p := range parts {
			b, _ := json.Marshal(p)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
			w.(http.Flusher).Flush()
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{}}],\"timings\":{\"prompt_n\":5,\"predicted_n\":3,\"predicted_per_second\":6}}\n\ndata: [DONE]\n\n")
	}
}

func breaks(part string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", part)
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
}

func answersWith(code int, body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code); _, _ = io.WriteString(w, body) }
}

type page struct {
	t   *testing.T
	c   *Chats
	mux *http.ServeMux
}

func newPage(t *testing.T, dir, upstream string) *page {
	old := pauses
	pauses = []time.Duration{5 * time.Millisecond}
	t.Cleanup(func() { pauses = old })
	p := &page{t, &Chats{Dir: dir, Work: filepath.Join(dir, "work.json")}, http.NewServeMux()}
	(&Service{Upstream: upstream, PC: "pc", Chats: p.c}).Routes(p.mux, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{ID: 1, Name: "u", Admin: true})))
		})
	})
	return p
}

func (p *page) do(method, path, body string) (int, string) {
	w := httptest.NewRecorder()
	p.mux.ServeHTTP(w, httptest.NewRequest(method, "/api/localai/chats"+path, strings.NewReader(body)))
	return w.Code, w.Body.String()
}

func (p *page) ask(key, text string) {
	p.t.Helper()
	if c, b := p.do("POST", "/a/run", fmt.Sprintf(`{"key":%q,"title":"T","by":"pc","system":"be nice","msg":{"role":"user","content":%q}}`, key, text)); c != 200 {
		p.t.Fatalf("ask: %d %s", c, b)
	}
}

func (p *page) finish() chatDoc {
	p.t.Helper()
	if r := p.c.active(filepath.Join(p.c.Dir, "1", "a.json")); r != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r.wait(ctx)
		if ctx.Err() != nil {
			p.t.Fatal("the answer never ended")
		}
	}
	var d chatDoc
	_, b := p.do("GET", "/a", "")
	if err := json.Unmarshal([]byte(b), &d); err != nil {
		p.t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(p.c.Dir, "1", "*.run")); len(left) > 0 {
		p.t.Fatal("job file left behind")
	}
	return d
}

func last(d chatDoc) chatMsg { return d.Msgs[len(d.Msgs)-1] }

func TestRunAnswersOnceWithoutAPage(t *testing.T) {
	f := newFake(t, 32768, say("Hel", "lo"))
	p := newPage(t, t.TempDir(), f.URL)
	p.ask("k1", "hi")
	p.ask("k1", "hi") // the page didn't hear back and sent it again
	d := p.finish()
	p.ask("k1", "hi") // and once more after the answer
	d = p.finish()
	if len(d.Msgs) != 2 || last(d).Content != "Hello" || last(d).Error != "" || last(d).Pending || last(d).Stats == "" || len(f.asked()) != 1 {
		t.Fatalf("%+v, asked %d times", d.Msgs, len(f.asked()))
	}
	if b, _ := os.ReadFile(p.c.Work); !strings.Contains(string(b), "Hello") {
		t.Fatal("not logged for Improve")
	}
	p.ask("k2", "and now?")
	if d = p.finish(); len(d.Msgs) != 4 || !strings.Contains(f.asked()[1], `"content":"Hello"`) || strings.Count(f.asked()[1], `"system"`) != 1 {
		t.Fatalf("%+v %s", d.Msgs, f.asked()[1])
	}
}

func TestRunTriesAgain(t *testing.T) {
	stuck := strings.Repeat("the same\n", 9)
	for name, first := range map[string]func(http.ResponseWriter, *http.Request){
		"breaks in the middle": breaks("half an ans"),
		"model loading":        answersWith(503, `{"error":{"message":"Loading model"}}`),
		"server error":         answersWith(500, "oops"),
		"error in the stream": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, "data: {\"error\":{\"code\":500,\"message\":\"x\"}}\n\n")
		},
		"only thinking": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"hmm\"}}]}\n\ndata: [DONE]\n\n")
		},
		"stuck in a loop": say(stuck),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, 32768, first, say("whole answer"))
			p := newPage(t, t.TempDir(), f.URL)
			p.ask("k", "hi")
			if m := last(p.finish()); m.Content != "whole answer" || m.Error != "" || len(m.Log) == 0 {
				t.Fatalf("%+v", m)
			}
		})
	}
	t.Run("gives up in the end", func(t *testing.T) {
		f := newFake(t, 32768, breaks("x"))
		p := newPage(t, t.TempDir(), f.URL)
		p.ask("k", "hi")
		if m := last(p.finish()); m.Error == "" || len(f.asked()) != maxBroken {
			t.Fatalf("%+v after %d", m, len(f.asked()))
		}
		if c, _ := p.do("POST", "/a/run", `{"key":"k9","by":"pc","again":true}`); c != 200 {
			t.Fatal(c)
		}
		if d := p.finish(); len(d.Msgs) != 2 {
			t.Fatalf("again replaces the answer: %+v", d.Msgs)
		}
	})
	t.Run("a refusal is final", func(t *testing.T) {
		f := newFake(t, 32768, answersWith(400, `{"error":{"message":"bad image"}}`))
		p := newPage(t, t.TempDir(), f.URL)
		p.ask("k", "hi")
		if m := last(p.finish()); !strings.Contains(m.Error, "bad image") || len(f.asked()) != 1 {
			t.Fatalf("%+v", m)
		}
	})
}

func TestThinkFirst(t *testing.T) {
	onlyThinks := func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"hmm\"}}]}\n\ndata: [DONE]\n\n")
	}
	release := make(chan bool)
	f := newFake(t, 32768, func(w http.ResponseWriter, r *http.Request) { <-release; say("one")(w, r) }, onlyThinks, say("two"))
	p := newPage(t, t.TempDir(), f.URL)
	p.ask("k1", "easy")
	if c, b := p.do("POST", "/a/run", `{"key":"k2","by":"pc","think":true,"msg":{"content":"hard"}}`); c != 200 {
		t.Fatal(c, b)
	}
	close(release)
	for i := 0; len(f.asked()) < 3 && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	p.finish()
	var got []bool
	for _, a := range f.asked() {
		got = append(got, strings.Contains(a, `"enable_thinking":true`))
	}
	if !slices.Equal(got, []bool{false, true, false}) { // the waiting question thinks; its retry after an empty answer doesn't
		t.Fatalf("thinking per request: %v", got)
	}
}

func TestRunWaitsForThePCAndSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	p := newPage(t, dir, "http://127.0.0.1:1") // nobody there
	p.ask("k", "hi")
	time.Sleep(50 * time.Millisecond)
	r := p.c.active(filepath.Join(dir, "1", "a.json"))
	r.mu.Lock()
	note := r.note
	r.mu.Unlock()
	if !strings.Contains(note, "Can't reach") {
		t.Fatalf("note %q", note)
	}
	if c, _ := p.do("PUT", "/a", `{"id":"a","title":"T","msgs":[]}`); c != 409 {
		t.Fatal("nobody may overwrite a chat while it is answered", c)
	}
	if c, _ := p.do("POST", "/a/run", `{"key":"other","by":"pc","again":true}`); c != 409 {
		t.Fatal(c)
	}
	if _, b := p.do("GET", "", ""); !strings.Contains(b, `"busy":true`) {
		t.Fatal(b)
	}
	// The server dies: what is on the disk now is all that the next one has.
	next := t.TempDir()
	if err := os.CopyFS(next, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	p.do("DELETE", "/a/run", "")
	if m := last(p.finish()); m.Pending || !strings.Contains(m.Error, "stopped") {
		t.Fatalf("%+v", m)
	}
	f := newFake(t, 32768, say("here I am"))
	p = newPage(t, next, f.URL)
	if m := last(p.finish()); m.Content != "here I am" || m.Error != "" {
		t.Fatalf("%+v", m)
	}
}

func (p *page) idle() chatDoc {
	p.t.Helper()
	for i := 0; p.c.Busy(); i++ {
		if i > 500 {
			p.t.Fatal("never idle")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return p.finish()
}

func texts(d chatDoc) (s string) {
	for _, m := range d.Msgs {
		s += m.Content + "|"
	}
	return s
}

func TestRunQueue(t *testing.T) {
	hold := make(chan struct{})
	first := func(w http.ResponseWriter, r *http.Request) { <-hold; say("a1")(w, r) }
	f := newFake(t, 32768, first, say("a2"), say("a3"))
	dir := t.TempDir()
	p := newPage(t, dir, f.URL)
	p.ask("k1", "q1")
	p.ask("k2", "q2")
	p.ask("k2", "q2") // sent twice, waits once
	p.ask("kx", "oops")
	p.ask("k3", "q3")
	if c, _ := p.do("DELETE", "/a/run?key=kx", ""); c != 204 {
		t.Fatal(c)
	}
	if c, _ := p.do("DELETE", "/a/run?key=kx", ""); c != 409 {
		t.Fatal(c)
	}
	next, late := t.TempDir(), t.TempDir() // the server dies while they wait
	for _, d := range []string{next, late} {
		if err := os.CopyFS(d, os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
	}
	close(hold)
	if got := texts(p.idle()); got != "q1|a1|q2|a2|q3|a3|" {
		t.Fatal(got)
	}
	f = newFake(t, 32768, say("b1"), say("b2"), say("b3"))
	if got := texts(newPage(t, next, f.URL).idle()); got != "q1|b1|q2|b2|q3|b3|" {
		t.Fatal(got)
	}
	// It died after saving the first answer, before the job file was replaced.
	chat := filepath.Join(late, "1", "a.json")
	d, _ := readChat(chat)
	d.Msgs = []chatMsg{{Role: "user", Content: "q1"}, {Role: "assistant", Content: "a1", Key: "k1"}, {Role: "user", Content: "q2"}, {Role: "assistant", Key: "k2", Pending: true}}
	if err := writeFile(chat, d); err != nil {
		t.Fatal(err)
	}
	f = newFake(t, 32768, say("c2"), say("c3"))
	if got := texts(newPage(t, late, f.URL).idle()); got != "q1|a1|q2|c2|q3|c3|" {
		t.Fatal(got)
	}
}

func TestRunWatchAndStop(t *testing.T) {
	more := make(chan struct{})
	f := newFake(t, 32768, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"one \"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-more:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"two\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	p := newPage(t, t.TempDir(), f.URL)
	p.ask("k", "hi")
	srv := httptest.NewServer(p.mux)
	defer srv.Close()
	watch := func(until string) string { // connects anew each time, as a phone that wakes up
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		q, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/localai/chats/a/run", nil)
		res, err := srv.Client().Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		text := ""
		buf := make([]byte, 64<<10)
		for raw := ""; ; {
			n, err := res.Body.Read(buf)
			raw += string(buf[:n])
			for {
				ev, rest, ok := strings.Cut(raw, "\n\n")
				if !ok {
					break
				}
				raw = rest
				var e struct {
					Reset, Done bool
					C           string
				}
				if json.Unmarshal([]byte(strings.TrimPrefix(ev, "data: ")), &e) != nil {
					t.Fatalf("event %q", ev)
				}
				if e.Reset {
					text = ""
				}
				if text += e.C; text == until || e.Done {
					return text
				}
			}
			if err != nil {
				t.Fatalf("ended with %q: %v", text, err)
			}
		}
	}
	if got := watch("one "); got != "one " {
		t.Fatal(got)
	}
	close(more)
	if got := watch("one two"); got != "one two" {
		t.Fatal(got)
	}
	p.do("DELETE", "/a/run", "")
	if m := last(p.finish()); m.Content != "one two" || m.Error != "" || m.Pending {
		t.Fatalf("what was written stays: %+v", m)
	}
	p.ask("k2", "more")
	if c, _ := p.do("DELETE", "/a", ""); c != 204 {
		t.Fatal(c)
	}
	time.Sleep(100 * time.Millisecond)
	if c, _ := p.do("GET", "/a", ""); c != 404 || p.c.Busy() {
		t.Fatal("a deleted chat came back", c)
	}
}

func TestRunCompacts(t *testing.T) {
	long := strings.Repeat("word ", 1500)
	old, _ := json.Marshal(chatDoc{ID: "a", Title: "T", Msgs: []chatMsg{{Role: "user", Content: long}, {Role: "assistant", Content: long}, {Role: "user", Content: "q2"}, {Role: "assistant", Content: "a2"}}})
	f := newFake(t, 4096, say("the summary"), say("the answer"))
	p := newPage(t, t.TempDir(), f.URL)
	if c, b := p.do("PUT", "/a", string(old)); c != 200 {
		t.Fatal(b)
	}
	p.ask("k", "q3")
	d := p.finish()
	if len(d.Msgs) != 5 || d.Msgs[0].Role != "summary" || d.Msgs[0].Content != "the summary" || d.Msgs[0].N != 2 || d.Msgs[1].Content != "q2" || d.Msgs[3].Content != "q3" || last(d).Content != "the answer" {
		t.Fatalf("%+v", d.Msgs)
	}
	if a := f.asked()[1]; !strings.Contains(a, "the summary") || strings.Count(a, `"system"`) != 1 {
		t.Fatal(a)
	}
	// The model says it is too much although the estimate fits: compact, then ask again.
	f = newFake(t, 32768, answersWith(400, `{"error":{"type":"exceed_context_size_error","message":"too big"}}`), say("short"), say("fine"))
	p = newPage(t, t.TempDir(), f.URL)
	p.do("PUT", "/a", string(old))
	p.ask("k", "q3")
	if d = p.finish(); last(d).Content != "fine" || d.Msgs[0].Content != "short" {
		t.Fatalf("%+v", d.Msgs)
	}
	// Compact now, without a question.
	f = newFake(t, 32768, say("sum"))
	p = newPage(t, t.TempDir(), f.URL)
	p.do("PUT", "/a", string(old))
	if c, b := p.do("POST", "/a/run", `{"key":"c","by":"pc","compact":true}`); c != 200 {
		t.Fatal(b)
	}
	if d = p.finish(); len(d.Msgs) != 3 || d.Msgs[0].Content != "sum" || last(d).Content != "a2" {
		t.Fatalf("%+v", d.Msgs)
	}
}

func TestRunRefusesNonsense(t *testing.T) {
	p := newPage(t, t.TempDir(), "http://127.0.0.1:1")
	for _, b := range []string{`x`, `{"key":"k","by":"pc"}`, `{"key":"../k","by":"pc","msg":{"content":"x"}}`, `{"key":"k","by":"gpt","msg":{"content":"x"}}`, `{"key":"k","by":"pc","msg":{"content":" "}}`, `{"key":"k","by":"mini","msg":{"content":"x"}}`} {
		if c, _ := p.do("POST", "/a/run", b); c != 422 {
			t.Errorf("%s: %d", b, c)
		}
	}
	if c, _ := p.do("POST", "/a/run", `{"key":"k","by":"pc","again":true}`); c != 404 {
		t.Error(c)
	}
	// A chat that waits for an answer nobody writes any more.
	d, _ := json.Marshal(chatDoc{ID: "a", Title: "T", Msgs: []chatMsg{{Role: "user", Content: "q"}, {Role: "assistant", Pending: true}}})
	p.do("PUT", "/a", string(d))
	if m := last(p.finish()); m.Pending || m.Error == "" {
		t.Fatalf("%+v", m)
	}
}
