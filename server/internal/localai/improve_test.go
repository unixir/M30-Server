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
