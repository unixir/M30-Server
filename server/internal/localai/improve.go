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
func AddSample(file string, s Sample) { addTo(file, s, keepSamples) }

// keepWork is how many of US-1's own recent tasks each app keeps for Improve to review.
const keepWork = 50

// AddWork records a real task US-1 answered (Answer is US-1's), so the next Improve has Claude review it.
func AddWork(file string, s Sample) { addTo(file, s, keepWork) }

func addTo(file string, s Sample, keep int) {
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
	if len(list) > keep {
		list = list[len(list)-keep:]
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
	At       time.Time `json:"at"`
	Before   float64   `json:"before"` // Claude's 0-10 score for US-1 with the guide it had
	After    float64   `json:"after"`  // best score reached
	Kept     bool      `json:"kept"`   // a better guide was found and saved
	Notes    string    `json:"notes,omitempty"`
	Error    string    `json:"error,omitempty"`
	Tokens   int       `json:"tokens"`             // Claude tokens used
	Reviewed int       `json:"reviewed,omitempty"` // US-1's own tasks Claude reviewed this time
	UpTo     time.Time `json:"upTo,omitzero"`      // the newest of them: the next Improve starts after it
	Review   []Finding `json:"review,omitempty"`   // what Claude found in them
}

// Finding is Claude's verdict on one task US-1 did for real.
type Finding struct {
	App     string  `json:"app"`
	Task    string  `json:"task"` // the start of the task, so the owner can tell which one
	Score   float64 `json:"score"`
	Problem string  `json:"problem"`
}

type Improver struct {
	Dir       string            // holds guide.json and history.json
	Samples   map[string]string // app -> its samples file (tasks Claude answered: the reference)
	Work      map[string]string // app -> its work file (tasks US-1 answered for real: reviewed by Claude)
	JobsGuide string            // text file the job hunter daemon reads its learned instructions from
	Claude    func(ctx context.Context, system, prompt string) (string, int, int, error)

	mu      sync.Mutex
	running bool
	step    string
}

const (
	rounds    = 3
	maxReview = 24 // US-1 tasks reviewed per press, oldest first; the rest wait for the next press
)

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

func readSamples(files map[string]string) map[string][]Sample {
	out := map[string][]Sample{}
	for app, f := range files {
		var list []Sample
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &list) == nil && len(list) > 0 {
			out[app] = list
		}
	}
	return out
}

func (m *Improver) samples() map[string][]Sample { return readSamples(m.Samples) }

// since is when the last review ended: US-1's tasks after it are new.
func (m *Improver) since() time.Time {
	var t time.Time
	for _, r := range m.history() {
		if r.UpTo.After(t) {
			t = r.UpTo
		}
	}
	return t
}

// newWork is US-1's tasks since the last review, per app, oldest first.
func (m *Improver) newWork() map[string][]Sample {
	since := m.since()
	out := map[string][]Sample{}
	for app, list := range readSamples(m.Work) {
		for _, s := range list {
			if s.At.After(since) {
				out[app] = append(out[app], s)
			}
		}
		if len(out[app]) == 0 {
			delete(out, app)
		}
	}
	return out
}

func (m *Improver) status(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	running, step := m.running, m.step
	m.mu.Unlock()
	n, fresh := map[string]int{}, map[string]int{}
	for app, list := range m.samples() {
		n[app] = len(list)
	}
	for app, list := range m.newWork() {
		fresh[app] = len(list)
	}
	httpx.JSON(w, 200, map[string]any{"running": running, "step": step, "history": m.history(), "samples": n, "new": fresh, "guide": LoadGuide(m.Dir)})
}

func (m *Improver) start(base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if len(m.samples()) == 0 && len(m.newWork()) == 0 {
			httpx.Error(w, 400, "Nothing to learn from yet: US-1 hasn't done anything new since the last Improve")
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
	Score   float64 `json:"score"`
	Guide   Guide   `json:"guide"`
	Notes   string  `json:"notes"`
	Reviews []struct {
		Item    int     `json:"item"`
		Score   float64 `json:"score"`
		Problem string  `json:"problem"`
	} `json:"reviews"`
}

// test is one task US-1 answers again each round with the candidate guide; ref is Claude's answer, if any.
type test struct {
	app string
	s   Sample
	ref bool
}

// run first has Claude review everything US-1 did for real since the last press (up to maxReview tasks, as
// answered then). Then up to `rounds` guides are tried: each round US-1 answers the test tasks (Claude's examples,
// plus the newest reviewed task of each app) with the candidate guide, and one Claude call scores those answers and
// writes the next candidate. The best-scoring guide is kept.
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
		log.Printf("us-1 improve: reviewed %d, before %.1f, after %.1f, kept %v, %d Claude tokens %s", rec.Reviewed, rec.Before, rec.After, rec.Kept, rec.Tokens, rec.Error)
	}()
	samples, work := m.samples(), m.newWork()
	var review []test // oldest first across apps, capped
	for app, list := range work {
		for _, s := range list {
			review = append(review, test{app: app, s: s})
		}
	}
	slices.SortFunc(review, func(a, b test) int { return a.s.At.Compare(b.s.At) })
	review = review[:min(len(review), maxReview)]
	var tests []test
	for _, app := range slices.Sorted(maps.Keys(samples)) {
		for _, s := range samples[app] {
			tests = append(tests, test{app: app, s: s, ref: true})
		}
	}
	appSet := map[string]bool{}
	for _, t := range tests {
		appSet[t.app] = true
	}
	for i := len(review) - 1; i >= 0; i-- { // the newest reviewed task of each app is re-tested too
		if t := review[i]; !slices.ContainsFunc(tests, func(x test) bool { return x.app == t.app && !x.ref }) {
			tests = append(tests, t)
			appSet[t.app] = true
		}
	}
	apps := slices.Sorted(maps.Keys(appSet))

	var reviewText strings.Builder
	if len(review) > 0 {
		reviewText.WriteString("\n\n##### PART 1: US-1's real work since the last review, as it answered then (review each one)\n")
		for i, t := range review {
			fmt.Fprintf(&reviewText, "\n=== Item %d, app %q, %s\n--- Task (system prompt)\n%s\n--- Task (message, may be cut)\n%s\n--- US-1's answer\n%s\n",
				i+1, t.app, t.s.At.Format("2 Jan 15:04"), clip(t.s.System, 1500), clip(t.s.Prompt, 2500), clip(t.s.Answer, 2500))
		}
		reviewText.WriteString("\n\n##### PART 2: tests, answered again just now with the current extra instructions (score these)\n")
	}

	start := LoadGuide(m.Dir)
	cand, best := start, start
	for round := 1; round <= rounds; round++ {
		var cases strings.Builder
		for i, t := range tests {
			m.set(fmt.Sprintf("Round %d of %d: US-1 answering test %d of %d (%s)", round, rounds, i+1, len(tests), t.app))
			a, _, _, err := Ask(ctx, base, WithGuide(t.s.System, cand[t.app]), clip(t.s.Prompt, 30000), nil, 1500)
			if err != nil {
				rec.Error = "UniSense-1 stopped answering: " + err.Error()
				return
			}
			ref := "--- Claude's reference answer\n" + clip(t.s.Answer, 4000)
			if !t.ref {
				ref = "--- (no reference answer: a real task US-1 did, judge the answer on its own)"
			}
			fmt.Fprintf(&cases, "\n=== Test %d, app %q\n--- Task (system prompt)\n%s\n--- Task (message, may be cut)\n%s\n%s\n--- US-1's answer\n%s\n",
				i+1, t.app, clip(t.s.System, 3000), clip(t.s.Prompt, 6000), ref, clip(a, 4000))
		}
		m.set(fmt.Sprintf("Round %d of %d: Claude grading", round, rounds))
		if round == 1 && len(review) > 0 {
			m.set(fmt.Sprintf("Round 1 of %d: Claude reviewing %d of US-1's tasks and grading", rounds, len(review)))
		}
		cur, _ := json.Marshal(cand)
		extra := ""
		if round == 1 {
			extra = reviewText.String()
		}
		ans, in, out, err := m.Claude(ctx, graderSystem, fmt.Sprintf("Apps: %s\nCurrent extra instructions (JSON, empty = none yet): %s%s\n%s", strings.Join(apps, ", "), cur, extra, cases.String()))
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
			if len(review) > 0 { // reviewed: the next press starts after these
				rec.Reviewed, rec.UpTo = len(review), review[len(review)-1].s.At
				for _, f := range g.Reviews {
					if f.Item >= 1 && f.Item <= len(review) {
						t := review[f.Item-1]
						rec.Review = append(rec.Review, Finding{App: t.app, Task: clip(firstLine(t.s.Prompt), 90), Score: min(max(f.Score, 0), 10), Problem: clip(f.Problem, 400)})
					}
				}
			}
		}
		if g.Score > rec.After {
			rec.After, best = g.Score, cand
		}
		rec.Notes = g.Notes
		cand = g.Guide
	}
	if rec.After > rec.Before && !maps.Equal(best, start) {
		merged := maps.Clone(start) // apps not tested this time keep what they had
		maps.Copy(merged, best)
		if err := writeJSON(filepath.Join(m.Dir, "guide.json"), merged); err != nil {
			rec.Error = err.Error()
			return
		}
		rec.Kept = true
		if m.JobsGuide != "" && appSet["jobs"] {
			_ = os.WriteFile(m.JobsGuide, []byte(merged["jobs"]), 0o644)
		}
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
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

const graderSystem = `You improve UniSense-1 (US-1), a small local LLM (Qwen4-35B-A3B at 3-bit, no web access) that does tasks for its owner's apps: "stocks" (an Indian stock-portfolio analyst), "jobs" (scores job postings and writes resumes and cover letters), "career" (a coach for the owner's move to a full-stack .NET job: study plans, quiz questions, grading answers, chat) and "chat" (the owner's general chat with US-1).
PART 1, when present, is US-1's real work since the last review, exactly as it answered then. Review every item: score it 0 to 10 and name its main problem in one plain sentence ("" if none).
The tests are tasks US-1 just answered again with the current extra instructions. Some have the answer Claude gave earlier as a reference (it may have used web search, which US-1 cannot do, so don't penalize missing fresh facts); others are real US-1 tasks with no reference, judged on their own.
1. Score each test answer from 0 to 10 for how well it serves the app: exact output format (the apps parse JSON when the task asks for it), following every rule in the task, accuracy, and usefulness.
2. Write improved extra instructions for each app listed: short, concrete rules that fix the mistakes you saw in the tests and in PART 1 (format, missed steps, wrong emphasis, length, factual slips). They are appended to the app's own system prompt, so don't repeat it. No facts about one specific example. At most 200 words per app. Keep rules that already work.
Reply with JSON only: {"score": <average of the test scores, 0-10>, "scores": [<each test>], "reviews": [{"item": <PART 1 item number>, "score": 0-10, "problem": ".."}], "guide": {"<app>": "<instructions>"}, "notes": "<one or two plain sentences on what US-1 got wrong and what you changed>"}`
