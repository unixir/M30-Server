package localai

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLimits(t *testing.T) {
	l := &Limits{File: filepath.Join(t.TempDir(), "limit.json")}
	allow := false
	mux := http.NewServeMux()
	l.routes(mux, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !allow {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			h.ServeHTTP(w, r)
		})
	})
	do := func(method, body string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/api/localai/limit", strings.NewReader(body)))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if c, b := do("GET", ""); c != 200 || b != `{"pc":100,"mini":100}` {
		t.Fatalf("default: %d %s", c, b)
	}
	if c, _ := do("PUT", `{"pc":40}`); c != http.StatusForbidden || l.Get().PC != 100 {
		t.Fatalf("changed without admin: %d", c)
	}
	allow = true
	if c, b := do("PUT", `{"pc":40}`); c != 200 || b != `{"pc":40,"mini":100}` {
		t.Fatalf("set pc: %d %s", c, b)
	}
	if c, b := do("PUT", `{"mini":10}`); c != 200 || b != `{"pc":40,"mini":10}` {
		t.Fatalf("set mini keeps pc: %d %s", c, b)
	}
	for _, bad := range []string{`{"pc":9}`, `{"pc":101}`, `{"mini":0}`} {
		if c, _ := do("PUT", bad); c != 400 {
			t.Fatalf("%s: %d", bad, c)
		}
	}
	if v := l.Get(); v.PC != 40 || v.Mini != 10 {
		t.Fatalf("a refused limit was saved: %+v", v)
	}
}

func TestMiniThrottle(t *testing.T) {
	dir, proc := t.TempDir(), t.TempDir()
	fakeProc(t, proc, "41", "llama-server", "llama-server", "S", "1")
	fakeProc(t, proc, "50", "m30cloud", "m30cloud", "S", "1")
	var sent []string
	var at []time.Time
	m := &MiniPower{Dir: dir, Proc: proc, Send: func(pid int, s Signal) error {
		sent = append(sent, map[Signal]string{SigStop: "STOP", SigCont: "CONT", SigTerm: "TERM"}[s]+" "+strconv.Itoa(pid))
		at = append(at, time.Now())
		return nil
	}}
	m.cycle(20, 100*time.Millisecond) // switched off: left alone
	if err := m.Set(true); err != nil {
		t.Fatal(err)
	}
	m.cycle(100, 100*time.Millisecond)
	if len(sent) != 0 {
		t.Fatalf("paused while off or at 100%%: %v", sent)
	}
	m.cycle(20, 100*time.Millisecond)
	if strings.Join(sent, ",") != "STOP 41,CONT 41" {
		t.Fatalf("sent %v", sent)
	}
	if d := at[1].Sub(at[0]); d < 75*time.Millisecond {
		t.Fatalf("paused only %v of 100ms at 20%%", d)
	}
}
