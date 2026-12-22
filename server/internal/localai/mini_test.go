package localai

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"m30cloud/internal/auth"
)

// fakeProc writes a /proc entry for one process.
func fakeProc(t *testing.T, root, pid, comm, cmdline, state, rssKB string) {
	d := filepath.Join(root, pid)
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "comm"), []byte(comm+"\n"), 0o644)
	os.WriteFile(filepath.Join(d, "cmdline"), []byte(cmdline), 0o644)
	os.WriteFile(filepath.Join(d, "stat"), []byte(pid+" ("+comm+") "+state+" 1 2 3"), 0o644)
	os.WriteFile(filepath.Join(d, "status"), []byte("Name:\t"+comm+"\nVmRSS:\t "+rssKB+" kB\n"), 0o644)
}

func TestMiniPower(t *testing.T) {
	dir, proc := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(dir, "mini.pid"), []byte("40\n"), 0o644)
	fakeProc(t, proc, "40", "sh", "sh\x00/data/adb/m30-mini.sh\x00", "S", "900")
	fakeProc(t, proc, "41", "llama-server", "llama-server\x00-m\x00x.gguf", "S", "1200000")
	fakeProc(t, proc, "50", "m30cloud", "m30cloud", "S", "50000")
	var sent []string
	m := &MiniPower{Dir: dir, Proc: proc, Send: func(pid int, s Signal) error {
		sent = append(sent, map[Signal]string{SigStop: "STOP", SigCont: "CONT", SigTerm: "TERM"}[s]+" "+strconv.Itoa(pid))
		return nil
	}}

	// Off until switched on: the watcher pauses the launcher and stops the model.
	if m.On() {
		t.Fatal("Mini must be off until it is switched on")
	}
	if s := m.Status(); s.On || !s.Running || s.Memory != 1200000*1024 || !s.Launcher {
		t.Fatalf("status before: %+v", s)
	}
	m.enforce()
	if strings.Join(sent, ",") != "STOP 40,TERM 41" {
		t.Fatalf("off: sent %v", sent)
	}

	// The stopped model lingers as a zombie while the launcher is paused: that is not running.
	fakeProc(t, proc, "41", "llama-server", "", "Z", "0")
	if s := m.Status(); s.Running {
		t.Fatalf("a zombie counted as running: %+v", s)
	}

	// Switched on: the flag is written and the paused launcher resumes (it starts the model itself).
	sent = nil
	fakeProc(t, proc, "40", "sh", "sh\x00/data/adb/m30-mini.sh\x00", "T", "900")
	os.RemoveAll(filepath.Join(proc, "41"))
	if err := m.Set(true); err != nil || !m.On() {
		t.Fatalf("on: %v, on=%v", err, m.On())
	}
	if strings.Join(sent, ",") != "CONT 40" {
		t.Fatalf("on: sent %v", sent)
	}

	// A pid file naming some other process (pids get reused) is left alone.
	sent = nil
	os.WriteFile(filepath.Join(dir, "mini.pid"), []byte("50\n"), 0o644)
	if err := m.Set(false); err != nil || m.On() {
		t.Fatalf("off: %v", err)
	}
	if len(sent) != 0 || m.Status().Launcher {
		t.Fatalf("signalled a process that isn't the launcher: %v", sent)
	}
}

func TestMiniRelaySwitchedOff(t *testing.T) {
	var hits int
	mini := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer mini.Close()
	req := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{Name: "u", Admin: true})))
		})
	}
	m := &MiniPower{Dir: t.TempDir(), Proc: t.TempDir(), Send: func(int, Signal) error { return nil }}
	mux := http.NewServeMux()
	(&Service{Upstream: "http://127.0.0.1:1", Mini: mini.URL, Power: m}).Routes(mux, req)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	if w := do("GET", "/api/localai/mini/health", ""); w.Code != http.StatusConflict || hits != 0 {
		t.Fatalf("switched off: code %d, %d requests reached Mini", w.Code, hits)
	}
	if w := do("PUT", "/api/localai/mini/power", `{"on":true}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":true`) {
		t.Fatalf("switch on: %d %s", w.Code, w.Body)
	}
	if w := do("GET", "/api/localai/mini/health", ""); w.Code != 200 || hits != 1 {
		t.Fatalf("switched on: code %d, hits %d", w.Code, hits)
	}
	if w := do("PUT", "/api/localai/mini/power", `{}`); w.Code != 400 {
		t.Fatalf("missing on: %d", w.Code)
	}
	if w := do("GET", "/api/localai/mini/power", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":true`) {
		t.Fatalf("status: %d %s", w.Code, w.Body)
	}
}

func TestMiniAutoOff(t *testing.T) {
	dir, proc := t.TempDir(), t.TempDir()
	cpu := func(ticks int) { // utime = ticks, stime = 0
		os.WriteFile(filepath.Join(proc, "41", "stat"), []byte("41 (llama-server) S 1 2 3 4 5 6 7 8 9 10 "+strconv.Itoa(ticks)+" 0 0"), 0o644)
	}
	fakeProc(t, proc, "41", "llama-server", "llama-server", "S", "1200000")
	cpu(1000)
	now := time.Now()
	m := &MiniPower{Dir: dir, Proc: proc, Now: func() time.Time { return now }, Send: func(int, Signal) error { return nil }}
	if m.IdleMin() != 60 {
		t.Fatal("default must be 60 minutes")
	}
	if err := m.Set(true); err != nil {
		t.Fatal(err)
	}
	m.autoOff() // starts the clock
	now = now.Add(59 * time.Minute)
	m.autoOff()
	if !m.On() {
		t.Fatal("switched off before the interval")
	}

	// Used during the hour: stays on, and the next hour is judged on its own.
	cpu(1000 + 5000)
	now = now.Add(2 * time.Minute)
	m.autoOff()
	if !m.On() {
		t.Fatal("switched off although the model was used")
	}
	now = now.Add(61 * time.Minute) // a quiet hour
	m.autoOff()
	if m.On() {
		t.Fatal("still on after an idle hour")
	}

	// 0 = never; a changed interval applies from the next check.
	m.SetIdleMin(0)
	m.Set(true)
	now = now.Add(48 * time.Hour)
	m.autoOff()
	if !m.On() {
		t.Fatal("0 minutes must never switch it off")
	}
	if err := m.SetIdleMin(-5); err == nil {
		t.Fatal("negative accepted")
	}
	m.SetIdleMin(10)
	m.autoOff()
	now = now.Add(11 * time.Minute)
	m.autoOff()
	if m.On() {
		t.Fatal("10-minute interval ignored")
	}

	// A slot that is answering keeps it on.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`[{"id":0,"is_processing":true}]`))
	}))
	defer srv.Close()
	m.URL, m.Key = srv.URL, "k"
	m.Set(true)
	m.autoOff()
	now = now.Add(11 * time.Minute)
	m.autoOff()
	if !m.On() {
		t.Fatal("switched off while answering")
	}
}
