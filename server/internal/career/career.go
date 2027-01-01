// Package career is the owner's coach for moving into a full-stack .NET job: a study plan made from the job
// hunter's resume, a daily work log and quiz results; 10 open questions, each replaced as soon as it is answered;
// every answered question kept; and a chat. The AI is Claude, or UniSense-1 when picked and the PC is on.
package career

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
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
	"m30cloud/internal/localai"
)

const (
	goal     = 10 // questions open at once, and the daily target
	poolMin  = 5  // spare questions kept ready, so an answered one is replaced at once
	day      = "2006-01-02"
	maxGiven = 4000 // room for a code answer
)

type Service struct {
	Dir           string // state.json lives here
	ResumeFile    string // the job hunter's resume.json: what the owner already knows ("" = none)
	US1           string // UniSense-1 on the owner's PC, used when picked and up
	Mini, MiniKey string // US-1 Mini on this phone, used when picked and up
	US1Dir        string // US-1's learned instructions, and its work log that Improve has Claude review
	Claude        func(ctx context.Context, system, prompt string) (string, int, int, error)
	ToolDir       string // the C# tool is unpacked here: readable by the sandbox user, writable only by root

	mu      sync.Mutex // guards state.json and the fields below
	busy    string     // what the AI is doing in the background, shown on the page
	lastErr string     // the last background failure; nothing retries on its own until the user asks
}

type Topic struct {
	Name  string `json:"name"`
	Why   string `json:"why"`
	Level int    `json:"level"` // the AI's estimate of the owner's skill: 0 new, 1 basic, 2 working, 3 strong
}

type Question struct {
	ID       string    `json:"id"`
	Topic    string    `json:"topic"`
	Kind     string    `json:"kind"`           // "mcq", "short" (a one-line answer) or "code" (written in Lang)
	Lang     string    `json:"lang,omitempty"` // code: one of langs
	Q        string    `json:"q"`
	Choices  []string  `json:"choices,omitempty"`
	Answer   string    `json:"answer,omitempty"` // mcq: the right choice's letter; short: a model answer
	Explain  string    `json:"explain,omitempty"`
	Given    string    `json:"given,omitempty"`
	Correct  bool      `json:"correct"`
	Feedback string    `json:"feedback,omitempty"`
	At       time.Time `json:"at"` // when it was answered
}

type Entry struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

type Chat struct {
	At time.Time `json:"at"`
	Q  string    `json:"q"`
	A  string    `json:"a"`
}

type State struct {
	Target  string     `json:"target"`
	AI      string     `json:"ai"` // "" = Claude, "us-1" = UniSense-1 while it's up
	Topics  []Topic    `json:"topics"`
	Lacking string     `json:"lacking"` // the AI's note on the gaps and what to study next
	PlanAt  time.Time  `json:"planAt"`
	Open    []Question `json:"open"`
	Pool    []Question `json:"pool"`
	Done    []Question `json:"done"` // every answered question, oldest first
	Log     []Entry    `json:"log"`
	Chat    []Chat     `json:"chat"`
}

const defaultTarget = "Full-stack .NET developer (C#, ASP.NET Core, EF Core, SQL, React)"

func (s *Service) file() string { return filepath.Join(s.Dir, "state.json") }

// load and save run under s.mu.
func (s *Service) load() State {
	st := State{Target: defaultTarget}
	if b, err := os.ReadFile(s.file()); err == nil {
		if err := json.Unmarshal(b, &st); err != nil {
			log.Printf("career: %v", err)
		}
	}
	return st
}

func (s *Service) save(st State) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	tmp := s.file() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.file())
}

// update changes the saved state under the lock.
func (s *Service) update(f func(*State) error) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.load()
	if err := f(&st); err != nil {
		return st, err
	}
	return st, s.save(st)
}

func (s *Service) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	admin := func(h http.HandlerFunc) http.Handler {
		return req(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !auth.FromContext(r.Context()).Admin {
				httpx.Error(w, http.StatusForbidden, "admins only")
				return
			}
			h(w, r)
		}))
	}
	mux.Handle("GET /api/career", admin(s.get))
	mux.Handle("GET /api/career/history", admin(s.history))
	mux.Handle("PUT /api/career/settings", admin(s.putSettings))
	mux.Handle("POST /api/career/run", admin(s.runNow))
	mux.Handle("POST /api/career/answer", admin(s.answer))
	mux.Handle("POST /api/career/log", admin(s.addLog))
	mux.Handle("DELETE /api/career/log", admin(s.deleteLog))
	mux.Handle("POST /api/career/ask", admin(s.ask))
	mux.Handle("POST /api/career/check", admin(s.check))
	mux.Handle("POST /api/career/runcode", admin(s.run))
}

// ---------- the page ----------

type TopicView struct {
	Topic
	Asked int `json:"asked"`
	Right int `json:"right"`
}

type view struct {
	Target  string      `json:"target"`
	AI      string      `json:"ai"`
	Topics  []TopicView `json:"topics"`
	Lacking string      `json:"lacking"`
	PlanAt  time.Time   `json:"planAt"`
	Open    []Question  `json:"open"`
	Today   int         `json:"today"`
	Goal    int         `json:"goal"`
	Streak  int         `json:"streak"`
	Total   int         `json:"total"`
	Right   int         `json:"right"`
	Log     []Entry     `json:"log"` // newest first
	Chat    []Chat      `json:"chat"`
	Busy    string      `json:"busy"`
	Error   string      `json:"error"`
}

// Busy says whether the AI is writing questions or a plan in the background.
func (s *Service) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy != ""
}

func (s *Service) get(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	st := s.load()
	busy, lastErr := s.busy, s.lastErr
	s.mu.Unlock()
	if busy == "" && lastErr == "" && need(st) {
		s.kick(false)
		busy = "Writing new questions…"
	}
	now := time.Now()
	v := view{Target: st.Target, AI: st.AI, Lacking: st.Lacking, PlanAt: st.PlanAt, Goal: goal, Busy: busy, Error: lastErr,
		Streak: streak(st.Done, now), Chat: st.Chat, Total: len(st.Done), Open: []Question{}, Log: []Entry{}}
	stats := map[string][2]int{}
	for _, q := range st.Done {
		n := stats[q.Topic]
		n[0]++
		if q.Correct {
			n[1]++
			v.Right++
		}
		stats[q.Topic] = n
		if q.At.Local().Format(day) == now.Format(day) {
			v.Today++
		}
	}
	for _, t := range st.Topics {
		v.Topics = append(v.Topics, TopicView{t, stats[t.Name][0], stats[t.Name][1]})
	}
	for _, q := range st.Open { // the answers stay on the server until the question is answered
		q.Answer, q.Explain = "", ""
		v.Open = append(v.Open, q)
	}
	for i := len(st.Log) - 1; i >= 0 && len(v.Log) < 30; i-- {
		v.Log = append(v.Log, st.Log[i])
	}
	httpx.JSON(w, 200, v)
}

func need(st State) bool { return len(st.Topics) == 0 || len(st.Open)+len(st.Pool) < goal+poolMin }

// streak counts the days in a row, up to today, on which the daily goal was met. Today counts once it is met.
func streak(done []Question, now time.Time) int {
	per := map[string]int{}
	for _, q := range done {
		per[q.At.Local().Format(day)]++
	}
	d := now
	if per[d.Format(day)] < goal {
		d = d.AddDate(0, 0, -1)
	}
	n := 0
	for per[d.Format(day)] >= goal {
		n++
		d = d.AddDate(0, 0, -1)
	}
	return n
}

func (s *Service) history(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	done := s.load().Done
	s.mu.Unlock()
	slices.Reverse(done)
	if done == nil {
		done = []Question{}
	}
	httpx.JSON(w, 200, done)
}

func (s *Service) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct{ Target, AI string }
	if !httpx.Read(w, r, &in) {
		return
	}
	in.Target = strings.TrimSpace(in.Target)
	ep, local := localai.Pick(in.AI, s.US1, s.Mini, s.MiniKey)
	if in.Target == "" || len(in.Target) > 200 || (in.AI != "" && !local) {
		httpx.Error(w, 400, "give a target role (up to 200 characters) and an AI of \"\", \"us-1\" or \"us-1-mini\"")
		return
	}
	if local && !ep.Up(r.Context()) {
		if in.AI == localai.MiniModel {
			httpx.Error(w, 409, "US-1 Mini is not running: switch it on in Settings first")
		} else {
			httpx.Error(w, 409, "UniSense-1 is offline: start it on your PC first")
		}
		return
	}
	if _, err := s.update(func(st *State) error { st.Target, st.AI = in.Target, in.AI; return nil }); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(204)
}

// runNow redoes the study plan (and questions for it) when asked, or retries after a failure.
func (s *Service) runNow(w http.ResponseWriter, r *http.Request) {
	var in struct{ Plan bool }
	if !httpx.Read(w, r, &in) {
		return
	}
	s.mu.Lock()
	busy := s.busy
	s.mu.Unlock()
	if busy != "" {
		httpx.Error(w, 409, busy)
		return
	}
	s.kick(in.Plan)
	w.WriteHeader(202)
}

func (s *Service) addLog(w http.ResponseWriter, r *http.Request) {
	var in struct{ Text string }
	if !httpx.Read(w, r, &in) {
		return
	}
	if in.Text = strings.TrimSpace(in.Text); in.Text == "" || len(in.Text) > 2000 {
		httpx.Error(w, 400, "write what you did (up to 2000 characters)")
		return
	}
	_, err := s.update(func(st *State) error {
		st.Log = append(st.Log, Entry{At: time.Now(), Text: in.Text})
		st.Log = st.Log[max(0, len(st.Log)-300):]
		return nil
	})
	if err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(204)
}

func (s *Service) deleteLog(w http.ResponseWriter, r *http.Request) {
	at, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("at"))
	if err != nil {
		httpx.Error(w, 400, "which entry? (at)")
		return
	}
	if _, err := s.update(func(st *State) error {
		st.Log = slices.DeleteFunc(st.Log, func(e Entry) bool { return e.At.Equal(at) })
		return nil
	}); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(204)
}

// ---------- answering ----------

func (s *Service) answer(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Given string }
	if !httpx.Read(w, r, &in) {
		return
	}
	if in.Given = strings.TrimSpace(in.Given); in.Given == "" || len(in.Given) > maxGiven {
		httpx.Error(w, 400, "write an answer (up to 4000 characters)")
		return
	}
	s.mu.Lock()
	st := s.load()
	i := slices.IndexFunc(st.Open, func(q Question) bool { return q.ID == in.ID })
	s.mu.Unlock()
	if i < 0 {
		httpx.Error(w, 404, "that question was already answered")
		return
	}
	q := st.Open[i]
	q.Given = in.Given
	if q.Kind == "mcq" {
		q.Correct = strings.EqualFold(in.Given, q.Answer)
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		var g struct {
			Correct  bool   `json:"correct"`
			Feedback string `json:"feedback"`
		}
		p := fmt.Sprintf("QUESTION: %s\nMODEL ANSWER: %s\nTHEIR ANSWER: %s\n", q.Q, q.Answer, q.Given)
		if q.Kind == "code" {
			p = "LANGUAGE: " + q.Lang + "\n" + p
		}
		a, err := s.askAI(ctx, st.AI, gradeSystem, p)
		if err == nil {
			err = decode(a, &g)
		}
		if err != nil {
			httpx.Error(w, 502, "couldn't grade it: "+err.Error())
			return
		}
		q.Correct, q.Feedback = g.Correct, clip(g.Feedback, 600)
	}
	q.At = time.Now()
	_, err := s.update(func(st *State) error {
		j := slices.IndexFunc(st.Open, func(o Question) bool { return o.ID == q.ID })
		if j < 0 {
			return errors.New("that question was already answered")
		}
		st.Open = slices.Delete(st.Open, j, j+1)
		st.Done = append(st.Done, q)
		if len(st.Pool) > 0 { // replaced at once
			st.Open, st.Pool = append(st.Open, st.Pool[0]), st.Pool[1:]
		}
		return nil
	})
	if err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	s.mu.Lock()
	idle := s.busy == ""
	s.mu.Unlock()
	if idle {
		s.kick(false) // tops the spare questions up; does nothing if there are enough
	}
	httpx.JSON(w, 200, q)
}

// ---------- the AI ----------

func (s *Service) askAI(ctx context.Context, ai, system, prompt string) (string, error) {
	if ep, local := localai.Pick(ai, s.US1, s.Mini, s.MiniKey); local && ep.Up(ctx) {
		if s.US1Dir != "" {
			system = localai.WithGuide(system, localai.LoadGuideFor(s.US1Dir, ep.Suffix())["career"])
		}
		a, _, _, err := ep.Ask(ctx, system, prompt, nil, 0)
		if err == nil && s.US1Dir != "" {
			localai.AddWork(filepath.Join(s.US1Dir, "work-career"+ep.Suffix()+".json"), localai.Sample{System: system, Prompt: prompt, Answer: a})
		}
		return a, err
	}
	if s.Claude == nil {
		return "", errors.New("no AI is set up")
	}
	a, _, _, err := s.Claude(ctx, system, prompt)
	return a, err
}

// kick makes the study plan if there is none (or plan is set), then writes questions until enough are ready,
// in the background. Failures are shown on the page and wait for the user's retry.
func (s *Service) kick(plan bool) {
	s.mu.Lock()
	if s.busy != "" {
		s.mu.Unlock()
		return
	}
	s.busy, s.lastErr = "Starting…", ""
	s.mu.Unlock()
	go func() {
		err := s.fill(plan)
		s.mu.Lock()
		s.busy = ""
		if err != nil {
			s.lastErr = err.Error()
			log.Printf("career: %v", err)
		}
		s.mu.Unlock()
	}()
}

func (s *Service) setBusy(m string) { s.mu.Lock(); s.busy = m; s.mu.Unlock() }

func (s *Service) fill(plan bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute) // US-1 on the PC is slow
	defer cancel()
	s.mu.Lock()
	st := s.load()
	s.mu.Unlock()
	if plan || len(st.Topics) == 0 {
		s.setBusy("Making your study plan…")
		var p struct {
			Topics  []Topic `json:"topics"`
			Lacking string  `json:"lacking"`
		}
		a, err := s.askAI(ctx, st.AI, planSystem, s.profile(st))
		if err == nil {
			err = decode(a, &p)
		}
		if err == nil && len(p.Topics) == 0 {
			err = errors.New("the AI made an empty study plan")
		}
		if err != nil {
			return fmt.Errorf("study plan: %w", err)
		}
		for i := range p.Topics {
			p.Topics[i].Name, p.Topics[i].Why = clip(p.Topics[i].Name, 80), clip(p.Topics[i].Why, 300)
			p.Topics[i].Level = min(3, max(0, p.Topics[i].Level))
		}
		if st, err = s.update(func(st *State) error {
			st.Topics, st.Lacking, st.PlanAt = p.Topics[:min(len(p.Topics), 25)], clip(p.Lacking, 1500), time.Now()
			return nil
		}); err != nil {
			return err
		}
	}
	for tries := 0; need(st) && tries < 3; tries++ {
		s.setBusy("Writing new questions…")
		qs, err := s.questions(ctx, st)
		if err != nil {
			return fmt.Errorf("questions: %w", err)
		}
		if st, err = s.update(func(st *State) error {
			st.Pool = append(st.Pool, qs...)
			n := min(len(st.Pool), goal-len(st.Open))
			st.Open, st.Pool = append(st.Open, st.Pool[:n]...), st.Pool[n:]
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) questions(ctx context.Context, st State) ([]Question, error) {
	var p strings.Builder
	p.WriteString(s.profile(st))
	p.WriteString("STUDY PLAN (topic: their level 0-3):\n")
	for _, t := range st.Topics {
		fmt.Fprintf(&p, "- %s: %d\n", t.Name, t.Level)
	}
	p.WriteString("ALREADY ASKED, do not repeat (newest last):\n")
	var asked []string
	for _, q := range slices.Concat(st.Done, st.Open, st.Pool) {
		asked = append(asked, "- "+clip(q.Q, 150))
	}
	p.WriteString(strings.Join(asked[max(0, len(asked)-80):], "\n"))
	p.WriteString("\nWrite 10 new questions now.\n")
	a, err := s.askAI(ctx, st.AI, questionsSystem, p.String())
	if err != nil {
		return nil, err
	}
	var out struct {
		Questions []Question `json:"questions"`
	}
	if err := decode(a, &out); err != nil {
		return nil, err
	}
	var qs []Question
	for _, q := range out.Questions {
		q.Q, q.Topic, q.Explain, q.Answer = clip(strings.TrimSpace(q.Q), 1500), clip(q.Topic, 80), clip(q.Explain, 800), strings.TrimSpace(q.Answer)
		q.Given, q.Correct, q.Feedback, q.At = "", false, "", time.Time{}
		if q.Topic == "" {
			q.Topic = "General"
		}
		if q.Kind == "mcq" {
			q.Answer = strings.ToUpper(q.Answer)
			if len(q.Choices) < 2 || len(q.Choices) > 6 || len(q.Answer) != 1 || int(q.Answer[0]-'A') >= len(q.Choices) || q.Answer[0] < 'A' {
				continue
			}
			mix(&q)
		} else if q.Kind == "code" {
			if !slices.Contains(langs, q.Lang) {
				q.Lang = "csharp"
			}
			if q.Answer == "" {
				continue
			}
		} else if q.Kind, q.Lang = "short", ""; q.Answer == "" {
			continue
		}
		if q.Q == "" {
			continue
		}
		q.ID = newID()
		qs = append(qs, q)
	}
	if len(qs) == 0 {
		return nil, errors.New("the AI wrote no usable questions")
	}
	return qs, nil
}

// fixedOrder finds choices and explanations that only make sense in the order they were written.
var fixedOrder = regexp.MustCompile(`(?i)\b(above|below)\b|\b(first|second|third|fourth|last|other) (option|choice|answer)|\b(option|choice|answer)s? \(?[A-F]\b|\b[A-F] (and|or) [A-F]\b|\([A-F]\)`)

// mix shuffles a question's choices: the AI puts the right one at B most of the time, which gives it away.
func mix(q *Question) {
	if fixedOrder.MatchString(strings.Join(q.Choices, "\n") + "\n" + q.Explain) {
		return
	}
	right := q.Choices[q.Answer[0]-'A']
	rand.Shuffle(len(q.Choices), func(i, k int) { q.Choices[i], q.Choices[k] = q.Choices[k], q.Choices[i] })
	q.Answer = string(rune('A' + slices.Index(q.Choices, right)))
}

// profile is what the AI knows about the owner: target, resume, work log, how the quizzes went.
func (s *Service) profile(st State) string {
	var p strings.Builder
	fmt.Fprintf(&p, "TODAY: %s\nTARGET ROLE: %s\n", time.Now().Format("2 Jan 2006"), st.Target)
	if r := s.resume(); r != "" {
		fmt.Fprintf(&p, "THEIR RESUME (what they already know):\n%s\n", r)
	}
	if len(st.Log) > 0 {
		p.WriteString("WHAT THEY DID AT WORK OR STUDIED RECENTLY (newest last):\n")
		for _, e := range st.Log[max(0, len(st.Log)-30):] {
			fmt.Fprintf(&p, "- %s: %s\n", e.At.Format("2 Jan"), clip(e.Text, 600))
		}
	}
	stats := map[string][2]int{}
	var misses []Question
	for _, q := range st.Done {
		n := stats[q.Topic]
		n[0]++
		if q.Correct {
			n[1]++
		} else {
			misses = append(misses, q)
		}
		stats[q.Topic] = n
	}
	if len(stats) > 0 {
		p.WriteString("QUIZ RESULTS BY TOPIC (right of asked):\n")
		for t, n := range stats {
			fmt.Fprintf(&p, "- %s: %d of %d\n", t, n[1], n[0])
		}
	}
	if len(misses) > 0 {
		p.WriteString("RECENT MISSES:\n")
		for _, q := range misses[max(0, len(misses)-10):] {
			fmt.Fprintf(&p, "- [%s] %s | they said: %s | right: %s\n", q.Topic, clip(q.Q, 200), clip(q.Given, 150), clip(q.Answer, 150))
		}
	}
	return p.String()
}

// resume is the job hunter's resume without contact details, which no prompt needs.
func (s *Service) resume() string {
	if s.ResumeFile == "" {
		return ""
	}
	b, err := os.ReadFile(s.ResumeFile)
	if err != nil {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return ""
	}
	delete(m, "contact")
	delete(m, "links")
	b, _ = json.Marshal(m)
	return clip(string(b), 8000)
}

func (s *Service) ask(w http.ResponseWriter, r *http.Request) {
	var in struct{ Q string }
	if !httpx.Read(w, r, &in) {
		return
	}
	if in.Q = strings.TrimSpace(in.Q); in.Q == "" || len(in.Q) > 2000 {
		httpx.Error(w, 400, "ask a question (up to 2000 characters)")
		return
	}
	s.mu.Lock()
	st := s.load()
	s.mu.Unlock()
	var p strings.Builder
	p.WriteString(s.profile(st))
	if st.Lacking != "" {
		fmt.Fprintf(&p, "YOUR LAST NOTE ON THEIR GAPS: %s\n", st.Lacking)
	}
	for _, c := range st.Chat[max(0, len(st.Chat)-2):] {
		fmt.Fprintf(&p, "EARLIER Q: %s\nEARLIER A: %s\n", c.Q, c.A)
	}
	fmt.Fprintf(&p, "QUESTION: %s\n", in.Q)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	a, err := s.askAI(ctx, st.AI, chatSystem, p.String())
	if err != nil {
		httpx.Error(w, 502, err.Error())
		return
	}
	c := Chat{At: time.Now(), Q: in.Q, A: strings.TrimSpace(a)}
	if _, err := s.update(func(st *State) error {
		st.Chat = append(st.Chat, c)
		st.Chat = st.Chat[max(0, len(st.Chat)-10):]
		return nil
	}); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	httpx.JSON(w, 200, c)
}

// decode reads the JSON object in an AI reply, which may come wrapped in a code fence or a sentence.
func decode(a string, v any) error {
	i, j := strings.Index(a, "{"), strings.LastIndex(a, "}")
	if i < 0 || j < i {
		return fmt.Errorf("the AI didn't reply with JSON: %q", clip(a, 200))
	}
	if err := json.Unmarshal([]byte(a[i:j+1]), v); err != nil {
		return fmt.Errorf("the AI's JSON is unreadable: %v", err)
	}
	return nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}

func newID() string {
	b := make([]byte, 8)
	crand.Read(b)
	return hex.EncodeToString(b)
}

const planSystem = `You coach one developer who wants a full-stack .NET job. From their target role, resume, work log and quiz results, make their study plan.
Reply with JSON only: {"topics":[{"name":"ASP.NET Core middleware","why":"one line: why it matters for the target role","level":1}],"lacking":"..."}
- 12 to 18 topics that full-stack .NET jobs and interviews need at their level (C#, ASP.NET Core, EF Core, SQL, the front end, testing, cloud, security, system design...). Short names.
- level: your honest estimate of their skill now: 0 new, 1 basic, 2 working, 3 strong. Quiz results outweigh the resume.
- lacking: under 120 words, plain English: where they are weakest and what to study this week, in order. Be direct and encouraging.`

// langs are the code editor's languages on the page.
var langs = []string{"csharp", "sql", "typescript", "javascript"}

const questionsSystem = `You write daily practice questions for one developer preparing for full-stack .NET interviews.
Reply with JSON only: {"questions":[{"topic":"a topic name from the plan","kind":"mcq","q":"...","choices":["...","...","...","..."],"answer":"B","explain":"one or two lines"},{"topic":"...","kind":"short","q":"...","answer":"a model answer","explain":"one or two lines"},{"topic":"...","kind":"code","lang":"csharp","q":"...","answer":"model code","explain":"one or two lines"}]}
- Exactly 10 questions: about 5 "mcq" (4 choices, answer is the right choice's letter), 3 "short" and 2 "code".
- "short": asks exactly ONE thing, answerable in one sentence of under 20 words. Never two questions joined with "and", "also" or a second "?".
- "code": asks them to write a small function, query or component (under 25 lines). lang is one of: csharp, sql, typescript, javascript. Say in q what to write (the method signature or table columns), so they need not guess.
- State every condition the answer depends on: input size and range, sorted or not and in which order, duplicates or not, gaps or not, nulls or empty input, what to return when nothing is found, the .NET or SQL version when it matters. E.g. not "given a sorted array, find a target" but "given an int[] sorted ascending with distinct values (gaps allowed), return the index of target or -1".
- Mostly the topics with low levels and the topics of recent misses; a few on strong topics to keep them fresh.
- Practical, the way real interviews ask: code behaviour, trade-offs, debugging, "what happens when". Short code snippets are fine; put them in fenced code blocks.
- Never repeat or rephrase an earlier question. Exactly one right choice in each mcq.`

const gradeSystem = `You grade one short answer to an interview question. Be fair: accept answers that are right in substance even when brief or worded differently; reject wrong or empty ones. For code (a LANGUAGE is given), judge whether the logic is right and handles the stated conditions; ignore small syntax slips a compiler would catch.
Reply with JSON only: {"correct":true,"feedback":"one or two lines: what was right, and what was missing or wrong"}`

const chatSystem = `You are the career coach and tutor of one developer moving into a full-stack .NET job. Use what you know about them below. Answer in plain English, under 300 words: short paragraphs and "-" lists, **bold**, and fenced code blocks when they help, but no headings or tables. When they ask what to study, be specific and practical; when they seem unmotivated, keep it short and give one small next step.`
