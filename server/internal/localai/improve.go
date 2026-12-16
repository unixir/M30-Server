package localai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/httpx"
)

// UniSense-1 gets better at the owner's apps without retraining: the apps keep a few real tasks that Claude
// answered (samples), and on request the Improver runs them through US-1, has Claude grade US-1's answers
// against its own and rewrite US-1's extra instructions per app (the guide), and keeps the best-scoring guide.

// Sample is one real task an app gave Claude, with Claude's answer as the reference.
type Sample struct {
	System string    `json:"system"`
	Prompt string    `json:"prompt"`
	Answer string    `json:"answer"`
	At     time.Time `json:"at"`
}

const keepSamples = 3 // per app: each round US-1 answers all of them, slowly

var sampleMu sync.Mutex

// AddSample keeps s as one of the newest examples in file (a JSON list).
func AddSample(file string, s Sample) {
	sampleMu.Lock()
	defer sampleMu.Unlock()
	var list []Sample
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	if s.At.IsZero() {
		s.At = time.Now()
	}
	list = append(list, s)
	if len(list) > keepSamples {
		list = list[len(list)-keepSamples:]
	}
	if err := writeJSON(file, list); err != nil {
		log.Printf("us-1 samples: %v", err)
	}
}

// Guide is US-1's learned extra instructions, per app ("stocks", "jobs").
type Guide map[string]string

func LoadGuide(dir string) Guide {
	g := Guide{}
	if b, err := os.ReadFile(filepath.Join(dir, "guide.json")); err == nil {
		_ = json.Unmarshal(b, &g)
	}
	return g
}

// WithGuide appends an app's learned instructions to its system prompt.
func WithGuide(system, extra string) string {
	if strings.TrimSpace(extra) == "" {
		return system
	}
	return system + "\n\nExtra instructions learned for you (follow them):\n" + extra
}

// Run is one press of Improve.
type Run struct {
	At     time.Time `json:"at"`
	Before float64   `json:"before"` // Claude's 0-10 score for US-1 with the guide it had
	After  float64   `json:"after"`  // best score reached
	Kept   bool      `json:"kept"`   // a better guide was found and saved
	Notes  string    `json:"notes,omitempty"`
	Error  string    `json:"error,omitempty"`
	Tokens int       `json:"tokens"` // Claude tokens used
}

type Improver struct {
	Dir       string            // holds guide.json and history.json
	Samples   map[string]string // app -> its samples file
	JobsGuide string            // text file the job hunter daemon reads its learned instructions from
	Claude    func(ctx context.Context, system, prompt string) (string, int, int, error)

	mu      sync.Mutex
	running bool
	step    string
}

const rounds = 3

func (m *Improver) set(step string) {
	m.mu.Lock()
	m.step = step
	m.mu.Unlock()
}

func (m *Improver) history() []Run {
	h := []Run{} // never null in JSON: the page reads it as a list
	if b, err := os.ReadFile(filepath.Join(m.Dir, "history.json")); err == nil {
		_ = json.Unmarshal(b, &h)
	}
	return h
}

func (m *Improver) samples() map[string][]Sample {
	out := map[string][]Sample{}
	for app, f := range m.Samples {
		var list []Sample
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &list) == nil && len(list) > 0 {
			out[app] = list
		}
	}
	return out
}

func (m *Improver) status(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	running, step := m.running, m.step
	m.mu.Unlock()
	n := map[string]int{}
	for app, list := range m.samples() {
		n[app] = len(list)
	}
	httpx.JSON(w, 200, map[string]any{"running": running, "step": step, "history": m.history(), "samples": n, "guide": LoadGuide(m.Dir)})
}

func (m *Improver) start(base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if len(m.samples()) == 0 {
			httpx.Error(w, 400, "Nothing to learn from yet: Stocks and Job Hunter keep examples as Claude works for them")
			return
		}
		if !Up(r.Context(), base) {
			httpx.Error(w, http.StatusConflict, "UniSense-1 is offline: start it on your PC first")
			return
		}
		m.mu.Lock()
		if m.running {
			m.mu.Unlock()
			httpx.Error(w, http.StatusConflict, "already improving")
			return
		}
		m.running, m.step = true, "Starting"
		m.mu.Unlock()
		go m.run(base)
		w.WriteHeader(http.StatusAccepted)
	}
}

type graded struct {
	Score float64 `json:"score"`
	Guide Guide   `json:"guide"`
	Notes string  `json:"notes"`
}

// run tries up to `rounds` guides: each round US-1 answers every sample with the candidate guide, then one
// Claude call scores those answers and writes the next candidate. The best-scoring guide is kept.
func (m *Improver) run(base string) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Hour)
	defer cancel()
	rec := Run{At: time.Now(), Before: -1, After: -1}
	defer func() {
		h := append(m.history(), rec)
		if len(h) > 30 {
			h = h[len(h)-30:]
		}
		_ = writeJSON(filepath.Join(m.Dir, "history.json"), h)
		m.mu.Lock()
		m.running, m.step = false, ""
		m.mu.Unlock()
		log.Printf("us-1 improve: before %.1f, after %.1f, kept %v, %d Claude tokens %s", rec.Before, rec.After, rec.Kept, rec.Tokens, rec.Error)
	}()
	samples := m.samples()
	apps := slices.Sorted(maps.Keys(samples))
	start := LoadGuide(m.Dir)
	cand, best := start, start
	for round := 1; round <= rounds; round++ {
		var cases strings.Builder
		for _, app := range apps {
			for i, s := range samples[app] {
				m.set(fmt.Sprintf("Round %d of %d: US-1 answering %s example %d", round, rounds, app, i+1))
				a, _, _, err := Ask(ctx, base, WithGuide(s.System, cand[app]), clip(s.Prompt, 30000), nil, 1500)
				if err != nil {
					rec.Error = "UniSense-1 stopped answering: " + err.Error()
					return
				}
				fmt.Fprintf(&cases, "\n=== App %q, example %d\n--- Task (system prompt)\n%s\n--- Task (message, may be cut)\n%s\n--- Claude's reference answer\n%s\n--- US-1's answer\n%s\n",
					app, i+1, clip(s.System, 3000), clip(s.Prompt, 6000), clip(s.Answer, 4000), clip(a, 4000))
			}
		}
		m.set(fmt.Sprintf("Round %d of %d: Claude grading", round, rounds))
		cur, _ := json.Marshal(cand)
		ans, in, out, err := m.Claude(ctx, graderSystem, fmt.Sprintf("Apps: %s\nCurrent extra instructions (JSON, empty = none yet): %s\n%s", strings.Join(apps, ", "), cur, cases.String()))
		rec.Tokens += in + out
		if err != nil {
			rec.Error = err.Error()
			break
		}
		g, err := parseGraded(ans, apps)
		if err != nil {
			rec.Error = err.Error()
			break
		}
		if round == 1 {
			rec.Before = g.Score
		}
		if g.Score > rec.After {
			rec.After, best = g.Score, cand
		}
		rec.Notes = g.Notes
		cand = g.Guide
	}
	if rec.After > rec.Before && !maps.Equal(best, start) {
		if err := writeJSON(filepath.Join(m.Dir, "guide.json"), best); err != nil {
			rec.Error = err.Error()
			return
		}
		rec.Kept = true
		if m.JobsGuide != "" {
			_ = os.WriteFile(m.JobsGuide, []byte(best["jobs"]), 0o644)
		}
	}
}

func parseGraded(ans string, apps []string) (graded, error) {
	var g graded
	i, j := strings.Index(ans, "{"), strings.LastIndex(ans, "}")
	if i < 0 || j < i || json.Unmarshal([]byte(ans[i:j+1]), &g) != nil {
		return g, errors.New("Claude's grading was unreadable")
	}
	next := Guide{}
	for _, app := range apps { // only the apps graded, each kept short
		next[app] = clip(strings.TrimSpace(g.Guide[app]), 2500)
	}
	g.Guide = next
	return g, nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n[…cut]"
}

func writeJSON(file string, v any) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

const graderSystem = `You improve UniSense-1 (US-1), a small local LLM (Qwen4-35B-A3B at 3-bit, no web access) that does tasks for its owner's apps: "stocks" (an Indian stock-portfolio analyst) and "jobs" (scores job postings and writes resumes and cover letters).
For each example you get the app's task, the answer Claude gave earlier (the reference; it may have used web search, which US-1 cannot do, so don't penalize missing fresh facts) and US-1's answer when given the current extra instructions.
1. Score each US-1 answer from 0 to 10 for how well it serves the app: exact output format (the apps parse JSON when the task asks for it), following every rule in the task, accuracy, and usefulness compared with the reference.
2. Write improved extra instructions for each app: short, concrete rules that fix the mistakes you saw (format, missed steps, wrong emphasis, length). They are appended to the app's own system prompt, so don't repeat it. No facts about one specific example. At most 200 words per app. Keep rules that already work.
Reply with JSON only: {"score": <average of the scores, 0-10>, "scores": [<each example>], "guide": {"<app>": "<instructions>"}, "notes": "<one or two plain sentences on what US-1 got wrong and what you changed>"}`
