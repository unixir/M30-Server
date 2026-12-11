// Package jobhunter is the admin panel's window onto the separate jobhunter daemon. They share a folder:
// the daemon reads config.json every 30 s and writes status.json; this package edits the first and shows the second.
package jobhunter

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

type Service struct{ Dir string } // empty = feature off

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
}

func (s *Service) readMap(name string) map[string]any {
	m := map[string]any{}
	if b, err := os.ReadFile(filepath.Join(s.Dir, name)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (s *Service) get(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, 200, map[string]any{"config": s.readMap("config.json"), "status": s.readMap("status.json"), "usage": s.readMap("usage.json")})
}

type settings struct {
	IntervalHours   int      `json:"intervalHours"`
	MinMatch        int      `json:"minMatch"`
	Paused          bool     `json:"paused"`
	ExcludeContract bool     `json:"excludeContract"`
	Titles          []string `json:"titles"`
	Locations       []string `json:"locations"`
	SkipSources     []string `json:"skipSources"`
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
	m := s.readMap("config.json")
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
}

// jobs lists what the daemon found worth looking at: ready resumes, matches still waiting for a resume, and
// near misses (50%+), best first. Rejected and filtered-out postings stay in the daemon's state file only.
func (s *Service) jobs(w http.ResponseWriter, _ *http.Request) {
	var st struct{ Jobs map[string]jobView }
	if b, err := os.ReadFile(filepath.Join(s.Dir, "state.json")); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	out := []jobView{}
	for _, j := range st.Jobs {
		if j.Status == "ready" || j.Status == "match" || (j.Status == "low" && j.Match >= 50) {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(i, k int) bool {
		if (out[i].Status == "ready") != (out[k].Status == "ready") {
			return out[i].Status == "ready"
		}
		return out[i].Priority > out[k].Priority
	})
	httpx.JSON(w, 200, out[:min(len(out), 150)])
}
