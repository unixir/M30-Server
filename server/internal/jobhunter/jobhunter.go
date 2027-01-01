// Package jobhunter is the admin panel's window onto the separate jobhunter daemon. They share a folder:
// the daemon reads config.json every 30 s and writes status.json; this package edits the first and shows the second.
package jobhunter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
	"m30cloud/internal/localai"
)

type Service struct {
	Dir string // empty = feature off
	US1 string // UniSense-1 (llama-server on the PC): "us-1" may only be chosen while it answers

	Claude func(ctx context.Context, system, prompt string) (string, int, int, error) // reads a new resume (resumes.go)
	res    resumeJob
}

func (s *Service) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	if s.Dir == "" {
		return
	}
	admin := func(h http.HandlerFunc) http.Handler {
		return req(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !auth.FromContext(r.Context()).Admin {
				httpx.Error(w, http.StatusForbidden, "admins only")
				return
			}
			h(w, r)
		}))
	}
	mux.Handle("GET /api/jobhunter", admin(s.get))
	mux.Handle("PUT /api/jobhunter/config", admin(s.put))
	mux.Handle("POST /api/jobhunter/run", admin(s.run))
	mux.Handle("GET /api/jobhunter/mails", admin(s.mails))
	mux.Handle("GET /api/jobhunter/jobs", admin(s.jobs))
	mux.Handle("POST /api/jobhunter/make", admin(s.make))
	mux.Handle("POST /api/jobhunter/add", admin(s.add))
	mux.Handle("PUT /api/jobhunter/stage", admin(s.setStage))
	mux.Handle("PUT /api/jobhunter/keys", admin(s.putKeys))
	mux.Handle("GET /api/jobhunter/resumes", admin(s.getResumes))
	mux.Handle("POST /api/jobhunter/resumes", admin(s.addResume))
	mux.Handle("PUT /api/jobhunter/resumes", admin(s.useResume))
	mux.Handle("DELETE /api/jobhunter/resumes", admin(s.deleteResume))
}

// boardKeys are the job-board API keys the panel may set in the daemon's .env (it re-reads .env every 30 s).
// The Claude token and mail settings in the same file are never read back or changed here.
var boardKeys = []string{"ADZUNA_APP_ID", "ADZUNA_APP_KEY", "JOOBLE_KEY"}

var keyRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`) // one line, nothing a shell or .env parser could misread

// envKeys says which board keys are set; values never leave the server.
func (s *Service) envKeys() map[string]bool {
	set := map[string]bool{}
	b, _ := os.ReadFile(filepath.Join(s.Dir, ".env"))
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok && slices.Contains(boardKeys, strings.TrimSpace(k)) {
			set[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`) != ""
		}
	}
	return set
}

// putKeys sets the board keys sent (an empty value clears that key) and keeps every other line of .env.
func (s *Service) putKeys(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if !httpx.Read(w, r, &in) {
		return
	}
	for k, v := range in {
		if !slices.Contains(boardKeys, k) {
			httpx.Error(w, 400, "unknown key "+k)
			return
		}
		if in[k] = strings.TrimSpace(v); in[k] != "" && !keyRe.MatchString(in[k]) {
			httpx.Error(w, 400, k+" should be letters, digits, - or _ only")
			return
		}
	}
	path := filepath.Join(s.Dir, ".env")
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		httpx.Error(w, 500, err.Error())
		return
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(b) == 0 {
		lines = nil
	}
	done := map[string]bool{}
	for i, l := range lines {
		k, _, ok := strings.Cut(strings.TrimSpace(l), "=")
		if v, want := in[strings.TrimSpace(k)]; ok && want && !strings.HasPrefix(strings.TrimSpace(l), "#") {
			lines[i] = strings.TrimSpace(k) + "=" + v
			done[strings.TrimSpace(k)] = true
		}
	}
	for _, k := range boardKeys { // fixed order, so the file stays tidy
		if v, want := in[k]; want && !done[k] {
			lines = append(lines, k+"="+v)
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	httpx.JSON(w, 200, s.envKeys())
}

func (s *Service) readMap(name string) map[string]any {
	m := map[string]any{}
	if b, err := os.ReadFile(filepath.Join(s.Dir, name)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// Busy says whether the daemon is searching right now (it writes that to status.json).
func (s *Service) Busy() bool {
	r, _ := s.readMap("status.json")["running"].(bool)
	return r
}

func (s *Service) get(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, 200, map[string]any{"config": s.readMap("config.json"), "status": s.readMap("status.json"), "usage": s.readMap("usage.json"), "keys": s.envKeys()})
}

type settings struct {
	IntervalHours   int      `json:"intervalHours"`
	MinMatch        int      `json:"minMatch"`
	Paused          bool     `json:"paused"`
	ExcludeContract bool     `json:"excludeContract"`
	Titles          []string `json:"titles"`
	Locations       []string `json:"locations"`
	SkipSources     []string `json:"skipSources"`
	AI              string   `json:"ai"` // "" = Claude, "us-1" = UniSense-1 on the PC
}

// boards are the job hunter's sources (its sources.go); the panel can turn each off.
var boards = []string{"remotive", "remoteok", "himalayas", "weworkremotely", "arbeitnow", "hn", "adzuna", "jooble"}

func cleanList(in []string) []string {
	out := []string{}
	for _, x := range in {
		if x = strings.TrimSpace(x); x != "" && len(x) <= 200 && len(out) < 20 {
			out = append(out, x)
		}
	}
	return out
}

// put changes only the keys the panel owns; anything else in config.json (models, caps) is preserved.
func (s *Service) put(w http.ResponseWriter, r *http.Request) {
	var in settings
	if !httpx.Read(w, r, &in) {
		return
	}
	if in.IntervalHours < 1 || in.IntervalHours > 48 {
		httpx.Error(w, 400, "frequency must be 1 to 48 hours")
		return
	}
	if in.MinMatch < 1 || in.MinMatch > 100 {
		httpx.Error(w, 400, "minimum match must be 1 to 100")
		return
	}
	in.Titles, in.Locations = cleanList(in.Titles), cleanList(in.Locations)
	if len(in.Titles) == 0 || len(in.Locations) == 0 {
		httpx.Error(w, 400, "give at least one job title and one location")
		return
	}
	skip := []string{}
	for _, b := range in.SkipSources {
		if slices.Contains(boards, b) && !slices.Contains(skip, b) {
			skip = append(skip, b)
		}
	}
	if len(skip) == len(boards) {
		httpx.Error(w, 400, "keep at least one job board on")
		return
	}
	if in.AI != "" && in.AI != localai.Model {
		httpx.Error(w, 400, "ai must be empty (Claude) or us-1")
		return
	}
	m := s.readMap("config.json")
	if in.AI == localai.Model && m["ai"] != localai.Model && !localai.Up(r.Context(), s.US1) {
		httpx.Error(w, http.StatusConflict, "UniSense-1 is offline: start it on your PC first")
		return
	}
	m["ai"] = in.AI
	m["skipSources"] = skip
	m["intervalHours"], m["minMatch"], m["paused"], m["excludeContract"] = in.IntervalHours, in.MinMatch, in.Paused, in.ExcludeContract
	m["titles"], m["locations"] = in.Titles, in.Locations
	b, _ := json.MarshalIndent(m, "", "  ")
	tmp := filepath.Join(s.Dir, "config.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	if err := os.Rename(tmp, filepath.Join(s.Dir, "config.json")); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// run asks the daemon for a search right now (it checks for this file every 30 s).
func (s *Service) run(w http.ResponseWriter, _ *http.Request) {
	if err := os.WriteFile(filepath.Join(s.Dir, "run-now"), nil, 0o644); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// mails returns the daemon's last-30-days mail log, newest first.
func (s *Service) mails(w http.ResponseWriter, _ *http.Request) {
	var recs []json.RawMessage
	if b, err := os.ReadFile(filepath.Join(s.Dir, "mails.json")); err == nil {
		_ = json.Unmarshal(b, &recs)
	}
	for i, j := 0, len(recs)-1; i < j; i, j = i+1, j-1 {
		recs[i], recs[j] = recs[j], recs[i]
	}
	if recs == nil {
		recs = []json.RawMessage{}
	}
	httpx.JSON(w, 200, recs)
}

type jobView struct {
	ID         string
	Source     string
	Title      string
	Company    string
	Location   string
	URL        string
	Status     string
	Match      int
	Priority   int
	ApplyEmail string
	RemoteIntl bool
	Folder     string
	Seen       time.Time
	Reason     string
	MakeErr    string   // the daemon's last failed resume or cover letter request
	Pending    []string // "resume" / "cover" requests the daemon has not picked up or finished yet
	Stage      string   // where the owner's application is (stageNames); kept in stages.json, which the daemon never touches
	StageAt    time.Time
	Stashed    bool
}

func (s *Service) state() map[string]jobView {
	var st struct{ Jobs map[string]jobView }
	if b, err := os.ReadFile(filepath.Join(s.Dir, "state.json")); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st.Jobs
}

// reqFile is where a click asks the daemon for one file; the daemon deletes it when done (its handleRequests).
func (s *Service) reqFile(kind, id string) string {
	h := sha256.Sum256([]byte(id))
	return filepath.Join(s.Dir, "requests", kind+"-"+hex.EncodeToString(h[:8])+".json")
}

// jobs lists what the daemon found worth looking at: matches (each can get a resume and cover letter on request)
// and near misses (50%+), best first. Rejected and filtered-out postings stay in the daemon's state file only.
func (s *Service) jobs(w http.ResponseWriter, _ *http.Request) {
	out := []jobView{}
	st := s.state()
	for _, j := range st {
		if j.Status == "ready" || j.Status == "match" || j.Status == "needtext" || (j.Status == "low" && j.Match >= 50) {
			for _, k := range append(kinds, "add") {
				if _, err := os.Stat(s.reqFile(k, j.ID)); err == nil {
					j.Pending = append(j.Pending, k)
				}
			}
			out = append(out, j)
		}
	}
	out = append(s.adding(st), out...)
	stages := s.stages()
	for i := range out {
		if g, ok := stages[out[i].ID]; ok {
			out[i].Stage, out[i].StageAt, out[i].Stashed = g.Stage, g.At, g.Stashed
		}
	}
	sort.SliceStable(out, func(i, k int) bool {
		if out[i].Stashed != out[k].Stashed {
			return out[k].Stashed // stashed last, so they never push live jobs past the cap
		}
		if a, b := out[i].Status == "adding" || out[i].Status == "needtext", out[k].Status == "adding" || out[k].Status == "needtext"; a != b {
			return a // yours to act on first
		}
		if (out[i].Status == "ready") != (out[k].Status == "ready") {
			return out[i].Status == "ready"
		}
		return out[i].Priority > out[k].Priority
	})
	httpx.JSON(w, 200, out[:min(len(out), 150)])
}

var kinds = []string{"resume", "cover"}

// stageNames an application can be at; no entry means "not applied".
var stageNames = []string{"applied", "heard", "interview", "offer", "rejected", "skipped"}

type stage struct {
	Stage   string
	At      time.Time
	Stashed bool `json:",omitempty"` // hidden from the list until restored; nothing is deleted
}

var stageMu sync.Mutex

func (s *Service) stages() map[string]stage {
	m := map[string]stage{}
	if b, err := os.ReadFile(filepath.Join(s.Dir, "stages.json")); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// setStage records how the owner's applications are going (Stage "" = not applied) and/or stashes or restores
// jobs, for one or many IDs at once; a field left out is left as it is.
func (s *Service) setStage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs     []string
		Stage   *string
		Stashed *bool
	}
	if !httpx.Read(w, r, &in) {
		return
	}
	if in.Stage != nil && *in.Stage != "" && !slices.Contains(stageNames, *in.Stage) {
		httpx.Error(w, 400, "unknown stage")
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > 500 {
		httpx.Error(w, 400, "1 to 500 jobs")
		return
	}
	st := s.state()
	for _, id := range in.IDs {
		if _, ok := st[id]; !ok {
			httpx.Error(w, 404, "no such job")
			return
		}
	}
	stageMu.Lock()
	defer stageMu.Unlock()
	m := s.stages()
	for _, id := range in.IDs {
		e := m[id]
		if in.Stage != nil {
			e.Stage, e.At = *in.Stage, time.Now().UTC()
		}
		if in.Stashed != nil {
			e.Stashed = *in.Stashed
		}
		if e.Stage == "" && !e.Stashed {
			delete(m, id)
		} else {
			m[id] = e
		}
	}
	b, _ := json.Marshal(m)
	p := filepath.Join(s.Dir, "stages.json")
	if err := os.WriteFile(p+".tmp", b, 0o644); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	if err := os.Rename(p+".tmp", p); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// make asks the daemon for a tailored resume or a cover letter for one match; it picks the request up within 30 s.
func (s *Service) make(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Kind string }
	if !httpx.Read(w, r, &in) {
		return
	}
	if !slices.Contains(kinds, in.Kind) {
		httpx.Error(w, 400, "kind must be resume or cover")
		return
	}
	j, ok := s.state()[in.ID]
	if !ok || (j.Status != "match" && j.Status != "ready") {
		httpx.Error(w, 400, "only jobs at or above your match level")
		return
	}
	b, _ := json.Marshal(map[string]string{"id": in.ID, "kind": in.Kind})
	p := s.reqFile(in.Kind, in.ID)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	// tmp + rename so the daemon (which globs *.json) never reads half a file.
	if err := os.WriteFile(p+".tmp", b, 0o644); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	if err := os.Rename(p+".tmp", p); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// addReq is a job the owner found elsewhere: the daemon reads the link (or uses the pasted description), scores it
// and lists it (its manual.go). Re-adding the same link updates it, e.g. to paste a description it couldn't read.
type addReq struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	URL      string `json:"url"`
	Title    string `json:"title"`
	Company  string `json:"company"`
	Location string `json:"location"`
	Text     string `json:"text"`
}

func manualID(u string) string {
	h := sha256.Sum256([]byte(u))
	return "manual-" + hex.EncodeToString(h[:6])
}

func (s *Service) add(w http.ResponseWriter, r *http.Request) {
	var in addReq
	if !httpx.Read(w, r, &in) {
		return
	}
	in.URL = strings.TrimSpace(in.URL)
	if u, err := url.Parse(in.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(in.URL) > 2000 {
		httpx.Error(w, 400, "give the job's full link, starting with https://")
		return
	}
	if len(in.Title) > 200 || len(in.Company) > 200 || len(in.Location) > 200 || len(in.Text) > 30000 {
		httpx.Error(w, 400, "too long: titles up to 200 characters, the description up to 30,000")
		return
	}
	in.Kind, in.ID, in.Text = "add", manualID(in.URL), strings.TrimSpace(in.Text)
	b, _ := json.Marshal(in)
	p := s.reqFile("add", in.ID)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	if err := os.WriteFile(p+".tmp", b, 0o644); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	if err := os.Rename(p+".tmp", p); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]string{"id": in.ID})
}

// adding lists added jobs the daemon hasn't picked up yet (it checks every 30 s), so they show at once.
func (s *Service) adding(st map[string]jobView) []jobView {
	out := []jobView{}
	names, _ := filepath.Glob(filepath.Join(s.Dir, "requests", "add-*.json"))
	for _, p := range names {
		var q addReq
		b, err := os.ReadFile(p)
		if err != nil || json.Unmarshal(b, &q) != nil {
			continue
		}
		if _, known := st[q.ID]; known {
			continue // listed already, marked Pending "add"
		}
		title := q.Title
		if title == "" {
			title = q.URL
		}
		out = append(out, jobView{ID: q.ID, Source: "Added by you", Title: title, Company: q.Company, URL: q.URL, Status: "adding", Pending: []string{"add"}})
	}
	return out
}
