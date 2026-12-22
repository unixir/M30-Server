package localai

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sync"
	"time"

	"m30cloud/internal/httpx"
)

// Limits holds how much of its device each model may use, 10-100%. The PC's limit covers UniSense-1 and UniSense-1
// Code (only one runs at a time): D:\LLM\Limit.ps1 there asks for it every few seconds and pauses the model for the
// rest of each second. Mini, on this phone, is paused the same way by MiniPower.Throttle.
type Limits struct {
	File string
	mu   sync.Mutex
}

type limits struct {
	PC   int `json:"pc"`
	Mini int `json:"mini"`
}

func validLimit(n int) bool { return n >= 10 && n <= 100 }

func (l *Limits) Get() limits {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.read()
}

func (l *Limits) read() limits {
	var v limits
	if b, err := os.ReadFile(l.File); err == nil {
		json.Unmarshal(b, &v)
	}
	if !validLimit(v.PC) {
		v.PC = 100
	}
	if !validLimit(v.Mini) {
		v.Mini = 100
	}
	return v
}

func (l *Limits) routes(mux *http.ServeMux, admin func(http.Handler) http.Handler) {
	// No login: the PC's script has no session, and these two numbers give nothing away.
	mux.HandleFunc("GET /api/localai/limit", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, l.Get())
	})
	mux.Handle("PUT /api/localai/limit", admin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ PC, Mini *int }
		if !httpx.Read(w, r, &in) {
			return
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		v := l.read()
		if in.PC != nil {
			v.PC = *in.PC
		}
		if in.Mini != nil {
			v.Mini = *in.Mini
		}
		if !validLimit(v.PC) || !validLimit(v.Mini) {
			httpx.Error(w, http.StatusBadRequest, "the limit must be 10 to 100")
			return
		}
		b, _ := json.Marshal(v)
		if err := os.WriteFile(l.File, b, 0o644); err != nil {
			httpx.Error(w, http.StatusInternalServerError, err.Error())
			return
		}
		httpx.JSON(w, http.StatusOK, v)
	})))
}

// Throttle keeps Mini to its limit until ctx ends, by pausing it for the rest of every second.
func (m *MiniPower) Throttle(ctx context.Context, l *Limits) {
	m.resume() // in case the app died while Mini was paused
	for ctx.Err() == nil {
		m.cycle(l.Get().Mini, time.Second)
	}
}

func (m *MiniPower) resume() {
	for pid := range m.models() {
		m.send(pid, SigCont)
	}
}

func (m *MiniPower) cycle(limit int, period time.Duration) {
	if limit >= 100 || !m.On() {
		time.Sleep(period)
		return
	}
	on := period * time.Duration(limit) / 100
	time.Sleep(on)
	pids := m.models()
	for pid := range pids {
		m.send(pid, SigStop)
	}
	time.Sleep(period - on)
	for pid := range pids {
		m.send(pid, SigCont)
	}
}
