package localai

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestImproveKeepsBestGuide(t *testing.T) {
	dir := t.TempDir()
	var systems []string
	pc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			b, _ := io.ReadAll(r.Body)
			systems = append(systems, string(b))
			w.Write([]byte(`{"choices":[{"message":{"content":"us-1 answer"}}]}`))
		}
	}))
	defer pc.Close()
	stocks, jobs := filepath.Join(dir, "s.json"), filepath.Join(dir, "j.json")
	for i := range 5 { // only the newest 3 are kept
		AddSample(stocks, Sample{System: "sys", Prompt: fmt.Sprint("q", i), Answer: "a"})
	}
	AddSample(jobs, Sample{System: "score", Prompt: "jobs q", Answer: "[]"})
	scores := []float64{4, 7, 5} // round 2's guide (written in round 1) scores best
	round := 0
	m := &Improver{Dir: dir, Samples: map[string]string{"stocks": stocks, "jobs": jobs}, JobsGuide: filepath.Join(dir, "guide.txt"),
		Claude: func(_ context.Context, _, prompt string) (string, int, int, error) {
			round++
			if !strings.Contains(prompt, "us-1 answer") || !strings.Contains(prompt, "q4") || strings.Contains(prompt, "q1\n") {
				t.Errorf("round %d prompt lacks the cases: %.300s", round, prompt)
			}
			return fmt.Sprintf(`Here: {"score": %v, "guide": {"stocks": "rule %d", "jobs": "jobs rule %d", "evil": "x"}, "notes": "n%d"}`, scores[round-1], round, round, round), 100, 10, nil
		}}
	m.running = true
	m.run(pc.URL)
	if round != 3 || len(systems) != 3*4 {
		t.Fatalf("rounds %d, US-1 calls %d", round, len(systems))
	}
	g := LoadGuide(dir)
	if g["stocks"] != "rule 1" || g["jobs"] != "jobs rule 1" || g["evil"] != "" {
		t.Fatalf("guide %v", g)
	}
	if b, _ := os.ReadFile(m.JobsGuide); string(b) != "jobs rule 1" {
		t.Fatalf("jobs guide %q", b)
	}
	if !strings.Contains(systems[len(systems)-1], "rule 2") { // round 3 tried round 2's guide
		t.Fatalf("round 3 system: %.300s", systems[len(systems)-1])
	}
	h := m.history()
	if len(h) != 1 || h[0].Before != 4 || h[0].After != 7 || !h[0].Kept || h[0].Tokens != 330 || m.running {
		t.Fatalf("history %+v running %v", h, m.running)
	}
}

func TestImproveStopsWhenPCGoesOff(t *testing.T) {
	dir := t.TempDir()
	AddSample(filepath.Join(dir, "s.json"), Sample{System: "s", Prompt: "p", Answer: "a"})
	m := &Improver{Dir: dir, Samples: map[string]string{"stocks": filepath.Join(dir, "s.json")},
		Claude: func(context.Context, string, string) (string, int, int, error) {
			t.Fatal("Claude called")
			return "", 0, 0, nil
		}}
	m.run("http://127.0.0.1:1")
	if h := m.history(); len(h) != 1 || h[0].Kept || !strings.Contains(h[0].Error, "stopped answering") {
		t.Fatalf("history %+v", h)
	}
	if _, err := os.Stat(filepath.Join(dir, "guide.json")); err == nil {
		t.Fatal("guide written")
	}
}

func TestImproveReviewsUS1WorkSinceLastTime(t *testing.T) {
	dir := t.TempDir()
	var asked []string
	pc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked = append(asked, string(b))
		w.Write([]byte(`{"choices":[{"message":{"content":"again"}}]}`))
	}))
	defer pc.Close()
	chat, career := filepath.Join(dir, "work-chat.json"), filepath.Join(dir, "work-career.json")
	for i := range 3 {
		AddWork(chat, Sample{System: "chat", Prompt: fmt.Sprint("chat task ", i, "\nmore"), Answer: fmt.Sprint("chat answer ", i)})
	}
	AddWork(career, Sample{System: "coach", Prompt: "career task", Answer: "career answer"})
	var prompts []string
	m := &Improver{Dir: dir, Work: map[string]string{"chat": chat, "career": career},
		Claude: func(_ context.Context, _, prompt string) (string, int, int, error) {
			prompts = append(prompts, prompt)
			return `{"score": 6, "reviews": [{"item": 1, "score": 3, "problem": "too long"}, {"item": 9, "score": 1}], "guide": {"chat": "be brief", "career": "c"}}`, 10, 1, nil
		}}
	m.status(httptest.NewRecorder(), nil)
	if n := m.newWork(); len(n["chat"]) != 3 || len(n["career"]) != 1 {
		t.Fatalf("new work %v", n)
	}
	m.run(pc.URL)
	// One re-test per app (its newest task), every round; all 4 tasks reviewed in round 1 only.
	if len(asked) != 2*rounds || !strings.Contains(asked[0], "career task") && !strings.Contains(asked[1], "career task") {
		t.Fatalf("US-1 asked %d times", len(asked))
	}
	if !strings.Contains(prompts[0], "chat answer 0") || !strings.Contains(prompts[0], "career answer") || strings.Contains(prompts[1], "PART 1") {
		t.Fatalf("review section: %.500s", prompts[0])
	}
	h := m.history()
	if len(h) != 1 || h[0].Reviewed != 4 || len(h[0].Review) != 1 || h[0].Review[0].Task != "chat task 0" || h[0].Review[0].Problem != "too long" {
		t.Fatalf("history %+v", h)
	}
	if len(m.newWork()) != 0 {
		t.Fatalf("reviewed work still new: %v", m.newWork())
	}
	AddWork(chat, Sample{System: "chat", Prompt: "later", Answer: "x"})
	if n := m.newWork(); len(n) != 1 || len(n["chat"]) != 1 || n["chat"][0].Prompt != "later" {
		t.Fatalf("after: %v", n)
	}
}

func TestImproveEveryAvailableModel(t *testing.T) {
	dir := t.TempDir()
	hit := map[string]int{}
	serve := func(name, key string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if key != "" && r.Header.Get("Authorization") != "Bearer "+key {
				w.WriteHeader(401)
				return
			}
			if r.URL.Path == "/health" {
				return
			}
			hit[name]++
			w.Write([]byte(`{"choices":[{"message":{"content":"answer"}}]}`))
		}))
	}
	pc, mini := serve("pc", ""), serve("mini", "k3y")
	defer pc.Close()
	defer mini.Close()
	stocks := filepath.Join(dir, "s.json")
	AddSample(stocks, Sample{System: "sys", Prompt: "q", Answer: "a"})
	miniChat := filepath.Join(dir, "work-chat-mini.json")
	AddWork(miniChat, Sample{Prompt: "hi", Answer: "mini said"})
	var graded []string
	m := &Improver{Dir: dir, Samples: map[string]string{"stocks": stocks}, MiniWork: map[string]string{"chat": miniChat}, US1: pc.URL, Mini: mini.URL, MiniKey: "k3y",
		Claude: func(_ context.Context, system, prompt string) (string, int, int, error) {
			graded = append(graded, system[:60])
			return fmt.Sprintf(`{"score": %d, "guide": {"stocks": "rule", "chat": "brief"}}`, len(graded)), 1, 1, nil // each guess scores higher
		}}
	rec := httptest.NewRecorder()
	m.start()(rec, httptest.NewRequest("POST", "/", nil))
	if rec.Code != 202 {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	for range 200 { // wait for both runs
		m.mu.Lock()
		r := m.running
		m.mu.Unlock()
		if !r {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if hit["pc"] == 0 || hit["mini"] == 0 {
		t.Fatalf("models asked: %v", hit)
	}
	if len(m.historyOf(m.us1(""))) != 1 || len(m.historyOf(m.mini())) != 1 {
		t.Fatalf("histories: %v / %v", m.historyOf(m.us1("")), m.historyOf(m.mini()))
	}
	if g := LoadGuideFor(dir, "-mini"); g["chat"] != "brief" || g["stocks"] != "rule" {
		t.Fatalf("mini guide %v", g)
	}
	if len(m.newWorkOf(m.mini())) != 0 {
		t.Fatal("mini work still new")
	}
	// Mini switched off: only US-1 is improved, and with nothing reachable the press is refused.
	mini.Close()
	m.up = nil
	m.US1 = ""
	rec = httptest.NewRecorder()
	m.start()(rec, httptest.NewRequest("POST", "/", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("nothing reachable: %d", rec.Code)
	}
}

func TestImproveSession(t *testing.T) {
	dir := t.TempDir()
	pc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			w.Write([]byte(`{"choices":[{"message":{"content":"answer"}}]}`))
		}
	}))
	defer pc.Close()
	stocks := filepath.Join(dir, "s.json")
	AddSample(stocks, Sample{System: "sys", Prompt: "q", Answer: "a"})
	calls := 0
	m := &Improver{Dir: dir, Samples: map[string]string{"stocks": stocks}, US1: pc.URL,
		Claude: func(context.Context, string, string) (string, int, int, error) {
			calls++
			time.Sleep(20 * time.Millisecond)
			return fmt.Sprintf(`{"score": %d, "guide": {"stocks": "rule"}}`, calls), 1, 1, nil
		}}
	wait := func() {
		for range 400 {
			m.mu.Lock()
			r := m.running
			m.mu.Unlock()
			if !r {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("never finished")
	}
	press := func(body string) int {
		rec := httptest.NewRecorder()
		m.start()(rec, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		return rec.Code
	}
	if press(`{"times": 99}`) != 400 || press(`{"minutes": -1}`) != 400 {
		t.Fatal("bad limits accepted")
	}
	// three times: three runs in the history
	if c := press(`{"times": 3}`); c != 202 {
		t.Fatal(c)
	}
	wait()
	if h := len(m.historyOf(m.us1(""))); h != 3 {
		t.Fatalf("times=3 made %d runs", h)
	}
	// a time limit that has already run out: the first run starts, no second one does
	before := len(m.historyOf(m.us1("")))
	m.Claude = func(context.Context, string, string) (string, int, int, error) {
		time.Sleep(1100 * time.Millisecond)
		return `{"score": 1, "guide": {}}`, 1, 1, nil
	}
	press(`{"times": 10, "minutes": 0}`)
	m.mu.Lock()
	m.until = time.Now().Add(100 * time.Millisecond)
	m.mu.Unlock()
	wait()
	if n := len(m.historyOf(m.us1(""))) - before; n < 1 || n > 2 {
		t.Fatalf("time limit: %d runs", n)
	}
	// stop: after the run in progress
	before = len(m.historyOf(m.us1("")))
	press(`{"times": 10}`)
	time.Sleep(200 * time.Millisecond)
	rec := httptest.NewRecorder()
	m.stopSession()(rec, httptest.NewRequest("DELETE", "/", nil))
	wait()
	if n := len(m.historyOf(m.us1(""))) - before; n < 1 || n > 2 {
		t.Fatalf("stop: %d runs", n)
	}
}
