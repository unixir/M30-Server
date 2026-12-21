// Package pycoach is the owner's Python course: short lessons grouped in tracks, a quiz at the end of each, and a
// dashboard with progress and knowledge scores. Lessons and questions are Markdown files built into the binary
// (content/), so nothing here depends on an AI. Code answers are marked by running them with hidden tests in the
// sandbox, the same one Career's Run uses.
package pycoach

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
	"m30cloud/internal/sandbox"
)

const (
	passPct   = 80 // a topic is done at this share of its questions right
	dayGoal   = 10 // questions a day
	maxGiven  = 4000
	maxEvents = 1000
	recent    = 20 // an area's score looks at its last answers
	minShown  = 3  // answers before an area gets a score
)

type Service struct {
	Dir string // state.json lives here
	// Exec runs Python source in the sandbox; nil = the real sandbox. Tests replace it.
	Exec func(ctx context.Context, code, stdin string) (sandbox.Result, error)

	mu      sync.Mutex // guards state.json
	verOnce sync.Once
	version string
}

type QState struct {
	Correct  bool      `json:"correct"`
	Given    string    `json:"given,omitempty"`
	Attempts int       `json:"attempts"`
	At       time.Time `json:"at"`
}

type TopicState struct {
	Opened  bool              `json:"opened,omitempty"`
	Done    bool              `json:"done,omitempty"` // stays set when the quiz is retried
	DoneAt  time.Time         `json:"doneAt,omitempty"`
	Answers map[string]QState `json:"answers,omitempty"` // by question id: the latest answer
}

// Event is one answered question, kept for the knowledge scores, the streak and the activity list.
type Event struct {
	At      time.Time `json:"at"`
	Topic   string    `json:"topic"`
	Q       string    `json:"q"`
	Area    string    `json:"area"`
	Correct bool      `json:"correct"`
}

type State struct {
	Topics map[string]*TopicState `json:"topics"`
	Events []Event                `json:"events"`
}

func (s *Service) file() string { return filepath.Join(s.Dir, "state.json") }

// load and save run under s.mu.
func (s *Service) load() State {
	st := State{Topics: map[string]*TopicState{}}
	if b, err := os.ReadFile(s.file()); err == nil {
		if err := json.Unmarshal(b, &st); err != nil {
			log.Printf("pycoach: %v", err)
		}
	}
	if st.Topics == nil {
		st.Topics = map[string]*TopicState{}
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

func (s *Service) update(f func(*State) error) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.load()
	if err := f(&st); err != nil {
		return st, err
	}
	return st, s.save(st)
}

func (s *Service) read() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func ts(st *State, id string) *TopicState {
	t := st.Topics[id]
	if t == nil {
		t = &TopicState{}
		st.Topics[id] = t
	}
	if t.Answers == nil {
		t.Answers = map[string]QState{}
	}
	return t
}

// need is how many questions must be right for a topic to count as done.
func need(t *Topic) int { return (len(t.Quiz)*passPct + 99) / 100 }

func right(ts *TopicState) (n int) {
	for _, a := range ts.Answers {
		if a.Correct {
			n++
		}
	}
	return n
}

// ---------- API ----------

type topicInfo struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Area      string `json:"area"`
	Minutes   int    `json:"minutes"`
	Questions int    `json:"questions"`
	Right     int    `json:"right"`    // right in the current round of the quiz
	Status    string `json:"status"`   // "done", "progress" or "new"
	Answered  int    `json:"answered"` // questions answered in the current round
}

type trackInfo struct {
	Track
	Topics []topicInfo `json:"topics"`
	Done   int         `json:"done"`
}

type areaInfo struct {
	Area
	Score  int `json:"score"` // % right over the last answers; -1 = too few answers yet
	N      int `json:"n"`     // answers it is based on
	Done   int `json:"done"`
	Topics int `json:"topics"`
}

type activity struct {
	At      time.Time `json:"at"`
	Topic   string    `json:"topic"`
	Title   string    `json:"title"`
	Correct bool      `json:"correct"`
}

type Overview struct {
	Tracks  []trackInfo `json:"tracks"`
	Areas   []areaInfo  `json:"areas"`
	Next    string      `json:"next"` // the topic to do next
	Done    int         `json:"done"`
	Total   int         `json:"total"`
	Answers int         `json:"answers"`
	Right   int         `json:"right"`
	Streak  int         `json:"streak"` // days in a row with an answer
	Today   int         `json:"today"`
	Goal    int         `json:"goal"`
	Recent  []activity  `json:"recent"`
	Python  string      `json:"python"` // the interpreter's version on the server, "" if there is none
}

func (s *Service) overview(ctx context.Context) Overview {
	st := s.read()
	o := Overview{Goal: dayGoal, Total: len(topics), Python: s.pythonVersion(ctx), Recent: []activity{}}
	byTrack := map[string]*trackInfo{}
	for _, tr := range Tracks {
		o.Tracks = append(o.Tracks, trackInfo{Track: tr, Topics: []topicInfo{}}) // [] not null: the page reads .length
	}
	for i := range o.Tracks {
		byTrack[o.Tracks[i].Key] = &o.Tracks[i]
	}
	areas := map[string]*areaInfo{}
	for _, a := range Areas {
		areas[a.Key] = &areaInfo{Area: a, Score: -1}
	}
	inProgress := ""
	for _, t := range topics {
		ts := st.Topics[t.ID]
		info := topicInfo{ID: t.ID, Title: t.Title, Area: t.Area, Minutes: t.Minutes, Questions: len(t.Quiz), Status: "new"}
		areas[t.Area].Topics++
		if ts != nil {
			info.Right, info.Answered = right(ts), len(ts.Answers)
			switch {
			case ts.Done:
				info.Status = "done"
			case ts.Opened || info.Answered > 0:
				info.Status = "progress"
			}
		}
		tr := byTrack[t.Track]
		tr.Topics = append(tr.Topics, info)
		if info.Status == "done" {
			tr.Done++
			o.Done++
			areas[t.Area].Done++
		}
		if info.Status == "progress" && inProgress == "" {
			inProgress = t.ID
		}
		if info.Status != "done" && o.Next == "" {
			o.Next = t.ID
		}
	}
	if inProgress != "" {
		o.Next = inProgress
	}
	// scores: each area's last answers
	seen := map[string]int{}
	for i := len(st.Events) - 1; i >= 0; i-- {
		e := st.Events[i]
		a := areas[e.Area]
		if a == nil || seen[e.Area] >= recent {
			continue
		}
		seen[e.Area]++
		a.N++
		if e.Correct {
			a.Score++ // a count until the pass below turns it into a percentage
		}
	}
	for _, a := range areas {
		if a.N < minShown {
			a.Score = -1
		} else {
			a.Score = (a.Score*100 + a.N/2) / a.N
		}
	}
	for _, a := range Areas {
		o.Areas = append(o.Areas, *areas[a.Key])
	}
	// streak and today
	days := map[string]bool{}
	now := time.Now()
	for _, e := range st.Events {
		days[e.At.In(now.Location()).Format(time.DateOnly)] = true
		o.Answers++
		if e.Correct {
			o.Right++
		}
		if e.At.In(now.Location()).Format(time.DateOnly) == now.Format(time.DateOnly) {
			o.Today++
		}
	}
	d := now
	if !days[d.Format(time.DateOnly)] {
		d = d.AddDate(0, 0, -1) // a streak survives until the day is over
	}
	for days[d.Format(time.DateOnly)] {
		o.Streak++
		d = d.AddDate(0, 0, -1)
	}
	for i := len(st.Events) - 1; i >= 0 && len(o.Recent) < 8; i-- {
		e := st.Events[i]
		if t := byID[e.Topic]; t != nil {
			o.Recent = append(o.Recent, activity{At: e.At, Topic: e.Topic, Title: t.Title, Correct: e.Correct})
		}
	}
	return o
}

// pythonVersion asks the server's interpreter once, e.g. "3.11.2".
func (s *Service) pythonVersion(ctx context.Context) string {
	s.verOnce.Do(func() {
		py, err := sandbox.Python()
		if err != nil {
			return
		}
		out, err := exec.CommandContext(ctx, py, "-c", "import platform;print(platform.python_version())").Output()
		if err == nil {
			s.version = strings.TrimSpace(string(out))
		}
	})
	return s.version
}

type questionView struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Q        string   `json:"q"`
	Choices  []string `json:"choices,omitempty"`
	Answered bool     `json:"answered"`
	Correct  bool     `json:"correct"`
	Given    string   `json:"given,omitempty"`
	Attempts int      `json:"attempts"`
	// sent with the page so the browser can mark mcq and output questions, and recognise the model answer, offline;
	// the page shows them only after an answer. (The hidden tests of code questions are never sent.)
	Answer  string `json:"answer,omitempty"`
	Model   string `json:"model,omitempty"`
	Explain string `json:"explain,omitempty"`
}

type topicView struct {
	topicInfo
	Track  string         `json:"track"`
	Lesson string         `json:"lesson"`
	Quiz   []questionView `json:"quiz"`
	Need   int            `json:"need"`
	Prev   string         `json:"prev,omitempty"`
	Nxt    string         `json:"next,omitempty"`
}

func (q *Question) reveal(v *questionView) {
	v.Explain = q.Explain
	v.Model = q.Model
	switch q.Kind {
	case "mcq":
		v.Answer = q.Answer
	case "output":
		v.Answer = q.Answer
	}
}

func (s *Service) topicView(t *Topic, st State) topicView {
	v := topicView{Track: t.Track, Lesson: t.Lesson, Need: need(t)}
	v.ID, v.Title, v.Area, v.Minutes, v.Questions, v.Status = t.ID, t.Title, t.Area, t.Minutes, len(t.Quiz), "new"
	ts := st.Topics[t.ID]
	if ts != nil {
		v.Right, v.Answered = right(ts), len(ts.Answers)
		switch {
		case ts.Done:
			v.Status = "done"
		case ts.Opened || v.Answered > 0:
			v.Status = "progress"
		}
	}
	for i := range t.Quiz {
		q := &t.Quiz[i]
		qv := questionView{ID: q.ID, Kind: q.Kind, Q: q.Q, Choices: q.Choices}
		if ts != nil {
			if a, ok := ts.Answers[q.ID]; ok {
				qv.Answered, qv.Correct, qv.Given, qv.Attempts = true, a.Correct, a.Given, a.Attempts
			}
		}
		q.reveal(&qv) // always: the page marks mcq and output answers itself, so it works with no network
		v.Quiz = append(v.Quiz, qv)
	}
	for i, x := range topics {
		if x.ID == t.ID {
			if i > 0 {
				v.Prev = topics[i-1].ID
			}
			if i+1 < len(topics) {
				v.Nxt = topics[i+1].ID
			}
		}
	}
	return v
}

type Result struct {
	Correct  bool   `json:"correct"`
	Answer   string `json:"answer,omitempty"`
	Model    string `json:"model,omitempty"`
	Explain  string `json:"explain,omitempty"`
	Output   string `json:"output,omitempty"` // code: what the tests printed
	TimedOut bool   `json:"timedOut,omitempty"`
	Done     bool   `json:"done"` // this answer completed the topic
	Right    int    `json:"right"`
}

func (s *Service) answer(w http.ResponseWriter, r *http.Request) {
	var in struct{ Topic, ID, Given string }
	if !httpx.Read(w, r, &in) {
		return
	}
	t := byID[in.Topic]
	if t == nil {
		httpx.Error(w, http.StatusNotFound, "no such topic")
		return
	}
	var q *Question
	for i := range t.Quiz {
		if t.Quiz[i].ID == in.ID {
			q = &t.Quiz[i]
		}
	}
	if q == nil {
		httpx.Error(w, http.StatusNotFound, "no such question")
		return
	}
	if len(in.Given) > maxGiven*5 || strings.TrimSpace(in.Given) == "" {
		httpx.Error(w, http.StatusBadRequest, "answer something first (up to a few thousand characters)")
		return
	}
	res := Result{Explain: q.Explain, Model: q.Model}
	switch q.Kind {
	case "mcq":
		res.Correct = strings.EqualFold(strings.TrimSpace(in.Given), q.Answer)
		res.Answer = q.Answer
	case "output":
		res.Correct = Loose(in.Given) == Loose(q.Answer)
		res.Answer = q.Answer
	case "code":
		if err := checkSize(in.Given); err != nil {
			httpx.Error(w, http.StatusBadRequest, err.Error())
			return
		}
		run, err := s.exec(r.Context(), in.Given+"\n\n\n"+q.Tests, "")
		if err != nil {
			httpx.Error(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		res.Correct, res.Output, res.TimedOut = run.Exit == 0 && !run.TimedOut, run.Output, run.TimedOut
	}
	given := in.Given
	if len(given) > maxGiven {
		given = given[:maxGiven]
	}
	_, err := s.update(func(st *State) error {
		ts := ts(st, t.ID)
		prev := ts.Answers[q.ID]
		ts.Answers[q.ID] = QState{Correct: res.Correct, Given: given, Attempts: prev.Attempts + 1, At: time.Now()}
		st.Events = append(st.Events, Event{At: time.Now(), Topic: t.ID, Q: q.ID, Area: t.Area, Correct: res.Correct})
		if len(st.Events) > maxEvents {
			st.Events = st.Events[len(st.Events)-maxEvents:]
		}
		res.Right = right(ts)
		if !ts.Done && res.Right >= need(t) {
			ts.Done, ts.DoneAt, res.Done = true, time.Now(), true
		}
		return nil
	})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.JSON(w, http.StatusOK, res)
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
	mux.Handle("GET /api/python", admin(func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, http.StatusOK, s.overview(r.Context()))
	}))
	mux.Handle("GET /api/python/topics/{id}", admin(func(w http.ResponseWriter, r *http.Request) {
		t := byID[r.PathValue("id")]
		if t == nil {
			httpx.Error(w, http.StatusNotFound, "no such topic")
			return
		}
		httpx.JSON(w, http.StatusOK, s.topicView(t, s.read()))
	}))
	mux.Handle("POST /api/python/topics/{id}/open", admin(func(w http.ResponseWriter, r *http.Request) {
		t := byID[r.PathValue("id")]
		if t == nil {
			httpx.Error(w, http.StatusNotFound, "no such topic")
			return
		}
		if _, err := s.update(func(st *State) error { ts(st, t.ID).Opened = true; return nil }); err != nil {
			httpx.Error(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.Handle("POST /api/python/topics/{id}/retry", admin(func(w http.ResponseWriter, r *http.Request) {
		t := byID[r.PathValue("id")]
		if t == nil {
			httpx.Error(w, http.StatusNotFound, "no such topic")
			return
		}
		st, err := s.update(func(st *State) error { ts(st, t.ID).Answers = map[string]QState{}; return nil })
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, err.Error())
			return
		}
		httpx.JSON(w, http.StatusOK, s.topicView(t, st))
	}))
	mux.Handle("POST /api/python/answer", admin(s.answer))
	mux.Handle("POST /api/python/check", admin(s.check))
	mux.Handle("POST /api/python/run", admin(s.run))
}
