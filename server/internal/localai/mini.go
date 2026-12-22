package localai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/httpx"
)

// MiniPower switches US-1 Mini on and off from Settings, and the choice survives reboots. It is off until switched
// on: idle, the model still holds over 1 GB of the phone's memory.
//
// llama-server runs on the Android side, started by m30-mini.sh: a root shell loop that starts it every 30 s when
// it is missing. That is outside this chroot, so the app cannot start it, but the two share the process table.
// Off: remove the flag file, pause the launcher loop (SIGSTOP, so a launcher older than the flag cannot start the
// model again) and stop llama-server, which frees its memory. On: write the flag and resume the loop, which starts
// the model within 30 s. Watch repeats this every 30 s, which also covers a reboot (m30-boot.sh starts a fresh loop
// before this app is up).
type MiniPower struct {
	Dir  string                        // the models folder shared with Android: mini.on (the flag) and mini.pid (the loop)
	Proc string                        // the process table, /proc; tests use a fake
	Send func(pid int, s Signal) error // nil = real signals
	URL  string                        // Mini's address and key, to ask whether it is answering right now (optional)
	Key  string
	Now  func() time.Time // tests; nil = time.Now
	mu   sync.Mutex

	// auto-off bookkeeping, guarded by am
	am    sync.Mutex
	pid   int       // the llama-server being watched
	ticks int64     // its CPU time (clock ticks) at the last check
	due   time.Time // when to look next
}

type Signal int

const (
	SigStop Signal = iota
	SigCont
	SigTerm
)

const miniProc = "llama-server"

func (m *MiniPower) flag() string { return filepath.Join(m.Dir, "mini.on") }

func (m *MiniPower) proc() string {
	if m.Proc == "" {
		return "/proc"
	}
	return m.Proc
}

func (m *MiniPower) send(pid int, s Signal) error {
	if m.Send != nil {
		return m.Send(pid, s)
	}
	return sendSignal(pid, s)
}

// On says whether the owner switched Mini on (the flag file exists).
func (m *MiniPower) On() bool {
	_, err := os.Stat(m.flag())
	return err == nil
}

// models lists running llama-server processes with their resident memory in bytes.
func (m *MiniPower) models() map[int]int64 {
	out := map[int]int64{}
	ents, _ := os.ReadDir(m.proc())
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		dir := filepath.Join(m.proc(), e.Name())
		if b, err := os.ReadFile(filepath.Join(dir, "comm")); err != nil || strings.TrimSpace(string(b)) != miniProc {
			continue
		}
		// A stopped model stays a zombie (no memory) while its parent, the paused launcher, can't reap it.
		if state(filepath.Join(dir, "stat")) == "Z" {
			continue
		}
		out[pid] = 0
		if b, err := os.ReadFile(filepath.Join(dir, "status")); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if f := strings.Fields(l); len(f) >= 2 && f[0] == "VmRSS:" {
					kb, _ := strconv.ParseInt(f[1], 10, 64)
					out[pid] = kb * 1024
				}
			}
		}
	}
	return out
}

// loop finds the launcher loop by its pid file, and checks the pid really is that script (pids get reused).
func (m *MiniPower) loop() (pid int, paused bool, ok bool) {
	b, err := os.ReadFile(filepath.Join(m.Dir, "mini.pid"))
	if err != nil {
		return 0, false, false
	}
	pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 1 {
		return 0, false, false
	}
	cmd, err := os.ReadFile(filepath.Join(m.proc(), strconv.Itoa(pid), "cmdline"))
	if err != nil || !strings.Contains(string(cmd), "m30-mini") {
		return 0, false, false
	}
	st := state(filepath.Join(m.proc(), strconv.Itoa(pid), "stat"))
	return pid, st == "T" || st == "t", true // T = stopped
}

// state reads a process's state letter from /proc/<pid>/stat ("pid (comm) S ...": it follows the last ')').
func state(stat string) string {
	b, err := os.ReadFile(stat)
	if err != nil {
		return ""
	}
	if i := strings.LastIndexByte(string(b), ')'); i >= 0 {
		if f := strings.Fields(string(b[i+1:])); len(f) > 0 {
			return f[0]
		}
	}
	return ""
}

// enforce makes the processes match the switch.
func (m *MiniPower) enforce() {
	m.mu.Lock()
	defer m.mu.Unlock()
	on := m.On()
	if pid, paused, ok := m.loop(); ok {
		if !on && !paused {
			if err := m.send(pid, SigStop); err != nil {
				log.Printf("localai: pausing the Mini launcher: %v", err)
			}
		} else if on && paused {
			if err := m.send(pid, SigCont); err != nil {
				log.Printf("localai: resuming the Mini launcher: %v", err)
			}
		}
	}
	if !on {
		for pid := range m.models() {
			if err := m.send(pid, SigTerm); err != nil {
				log.Printf("localai: stopping US-1 Mini: %v", err)
			}
		}
	}
}

// Set turns Mini on or off.
func (m *MiniPower) Set(on bool) error {
	if !on {
		if err := os.Remove(m.flag()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else if err := os.WriteFile(m.flag(), []byte("switched on in Settings\n"), 0o644); err != nil {
		return err
	}
	log.Printf("localai: US-1 Mini switched %s", map[bool]string{true: "on", false: "off"}[on])
	m.enforce()
	return nil
}

const defaultIdleMin = 60

// idleFile holds the auto-off interval in minutes; 0 = never switch off by itself.
func (m *MiniPower) idleFile() string { return filepath.Join(m.Dir, "mini.idle") }

// IdleMin is the auto-off interval in minutes (default 60; 0 = never).
func (m *MiniPower) IdleMin() int {
	b, err := os.ReadFile(m.idleFile())
	if err != nil {
		return defaultIdleMin
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || n < 0 {
		return defaultIdleMin
	}
	return n
}

// SetIdleMin saves the auto-off interval (0 = never, at most a week).
func (m *MiniPower) SetIdleMin(n int) error {
	if n < 0 || n > 7*24*60 {
		return errors.New("minutes must be 0 (never) to 10080")
	}
	m.resetClock()
	return os.WriteFile(m.idleFile(), []byte(strconv.Itoa(n)+"\n"), 0o644)
}

// resetClock starts a fresh idle interval at the next check.
func (m *MiniPower) resetClock() {
	m.am.Lock()
	m.due = time.Time{}
	m.am.Unlock()
}

func (m *MiniPower) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// cpuTicks is the CPU time (user + system, clock ticks) the model process has used since it started.
func (m *MiniPower) cpuTicks(pid int) int64 {
	b, err := os.ReadFile(filepath.Join(m.proc(), strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0
	}
	i := strings.LastIndexByte(string(b), ')')
	if i < 0 {
		return 0
	}
	f := strings.Fields(string(b[i+1:])) // f[0] is the state (field 3), so utime (14) is f[11] and stime (15) f[12]
	if len(f) < 13 {
		return 0
	}
	u, _ := strconv.ParseInt(f[11], 10, 64)
	st, _ := strconv.ParseInt(f[12], 10, 64)
	return u + st
}

// answering asks llama-server whether any slot is working on a request right now. False when it can't be asked.
func (m *MiniPower) answering() bool {
	if m.URL == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(m.URL, "/")+"/slots", nil)
	if err != nil {
		return false
	}
	if m.Key != "" {
		req.Header.Set("Authorization", "Bearer "+m.Key)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var slots []struct {
		Processing bool `json:"is_processing"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&slots) != nil {
		return false
	}
	for _, sl := range slots {
		if sl.Processing {
			return true
		}
	}
	return false
}

// idleTicks is how much CPU time (1/100 s) the model may use between two checks and still count as idle: an idle
// llama-server is nearly silent, a request burns seconds of CPU on four cores.
const idleTicks = 300

// autoOff switches Mini off when, for a whole interval, nothing used it. "Used" is judged from the process, so it
// covers every caller (chat, Stocks, Career, the job hunter, anything else on the phone): the model's CPU time grew
// by more than idleTicks since the last check, or a slot is answering right now. Called every 30 s by Watch.
func (m *MiniPower) autoOff() {
	m.am.Lock()
	defer m.am.Unlock()
	n := m.IdleMin()
	pids := m.models()
	if n == 0 || !m.On() || len(pids) == 0 {
		m.pid, m.due = 0, time.Time{} // nothing to watch; the clock starts when the model appears
		return
	}
	var pid int
	for p := range pids {
		pid = p
	}
	now, ticks := m.now(), m.cpuTicks(pid)
	if pid != m.pid || m.due.IsZero() { // newly started (or the interval changed): start a fresh interval
		m.pid, m.ticks, m.due = pid, ticks, now.Add(time.Duration(n)*time.Minute)
		return
	}
	if now.Before(m.due) {
		return
	}
	used := ticks-m.ticks > idleTicks || m.answering()
	m.ticks, m.due = ticks, now.Add(time.Duration(n)*time.Minute)
	if used {
		return
	}
	log.Printf("localai: US-1 Mini idle for %d min: switching it off to save battery", n)
	if err := m.Set(false); err != nil {
		log.Printf("localai: auto-off: %v", err)
	}
}

// Watch keeps the processes matching the switch until ctx ends.
func (m *MiniPower) Watch(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		m.enforce()
		m.autoOff()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type MiniStatus struct {
	On       bool  `json:"on"`       // the owner's choice
	Running  bool  `json:"running"`  // llama-server is a process right now (it may still be loading)
	Memory   int64 `json:"memory"`   // its resident memory in bytes
	Launcher bool  `json:"launcher"` // m30-mini.sh is alive; without it, switching on does nothing until a reboot
	IdleMin  int   `json:"idleMin"`  // switches itself off when unused for this many minutes; 0 = never
}

func (m *MiniPower) Status() MiniStatus {
	s := MiniStatus{On: m.On(), IdleMin: m.IdleMin()}
	for _, rss := range m.models() {
		s.Running = true
		s.Memory += rss
	}
	_, _, s.Launcher = m.loop()
	return s
}

func (m *MiniPower) routes(mux *http.ServeMux, admin func(http.Handler) http.Handler) {
	mux.Handle("GET /api/localai/mini/power", admin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, m.Status())
	})))
	mux.Handle("PUT /api/localai/mini/power", admin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On      *bool `json:"on"`
			IdleMin *int  `json:"idleMin"`
		}
		if !httpx.Read(w, r, &in) {
			return
		}
		if in.On == nil && in.IdleMin == nil {
			httpx.Error(w, http.StatusBadRequest, `send {"on": true|false} and/or {"idleMin": minutes}`)
			return
		}
		if in.IdleMin != nil {
			if err := m.SetIdleMin(*in.IdleMin); err != nil {
				httpx.Error(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if in.On != nil {
			if err := m.Set(*in.On); err != nil {
				httpx.Error(w, http.StatusInternalServerError, err.Error())
				return
			}
			m.resetClock()
		}
		httpx.JSON(w, http.StatusOK, m.Status())
	})))
}
