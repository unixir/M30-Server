// Package usage counts the AI tokens the app uses, per day and model, in one small JSON file.
package usage

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

// Count is one model's tally for a day. In counts every input token, cached ones included.
type Count struct {
	Calls int `json:"calls"`
	In    int `json:"in"`
	Out   int `json:"out"`
}

const keepDays = 90

var (
	mu   sync.Mutex
	file string
)

// Open sets the file counts are kept in. Until it is called, Add does nothing (tests).
func Open(path string) { mu.Lock(); file = path; mu.Unlock() }

// Add records one call of model on today's date (the server's time zone).
func Add(model string, in, out int) {
	if model == "" || in+out == 0 {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if file == "" {
		return
	}
	days := read(file)
	now := time.Now()
	d := now.Format(time.DateOnly)
	if days[d] == nil {
		days[d] = map[string]Count{}
	}
	c := days[d][model]
	c.Calls, c.In, c.Out = c.Calls+1, c.In+in, c.Out+out
	days[d][model] = c
	cut := now.AddDate(0, 0, -keepDays).Format(time.DateOnly)
	for k := range days {
		if k < cut {
			delete(days, k)
		}
	}
	b, _ := json.Marshal(days)
	if err := os.WriteFile(file+".tmp", b, 0o644); err != nil {
		log.Printf("usage: %v", err)
		return
	}
	if err := os.Rename(file+".tmp", file); err != nil {
		log.Printf("usage: %v", err)
	}
}

func read(path string) map[string]map[string]Count {
	days := map[string]map[string]Count{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &days)
	}
	return days
}

// Day returns one day's counts per model; jobHunterDir, when set, adds the job hunter daemon's own tally
// (it keeps one total for its Haiku and Sonnet calls, so it is one row).
func Day(date, jobHunterDir string) map[string]Count {
	mu.Lock()
	m := read(file)[date]
	mu.Unlock()
	if m == nil {
		m = map[string]Count{}
	}
	if jobHunterDir != "" {
		var jh map[string]struct{ Calls, Input, Output int }
		if b, err := os.ReadFile(filepath.Join(jobHunterDir, "usage.json")); err == nil && json.Unmarshal(b, &jh) == nil {
			if t, ok := jh[date]; ok && t.Input+t.Output > 0 {
				m["job-hunter"] = Count{Calls: t.Calls, In: t.Input, Out: t.Output}
			}
		}
	}
	return m
}

// Routes: GET /api/usage, admins only: today's tokens per model.
func Routes(mux *http.ServeMux, req func(http.Handler) http.Handler, jobHunterDir string) {
	mux.Handle("GET /api/usage", req(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !auth.FromContext(r.Context()).Admin {
			httpx.Error(w, http.StatusForbidden, "admins only")
			return
		}
		d := time.Now().Format(time.DateOnly)
		httpx.JSON(w, http.StatusOK, map[string]any{"date": d, "models": Day(d, jobHunterDir)})
	})))
}
