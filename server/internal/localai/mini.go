package localai

import (
	"context"
	"errors"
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
	mu   sync.Mutex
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

// Watch keeps the processes matching the switch until ctx ends.
func (m *MiniPower) Watch(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		m.enforce()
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
}

func (m *MiniPower) Status() MiniStatus {
	s := MiniStatus{On: m.On()}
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
			On *bool `json:"on"`
		}
		if !httpx.Read(w, r, &in) {
			return
		}
		if in.On == nil {
			httpx.Error(w, http.StatusBadRequest, `send {"on": true} or {"on": false}`)
			return
		}
		if err := m.Set(*in.On); err != nil {
			httpx.Error(w, http.StatusInternalServerError, err.Error())
			return
		}
		httpx.JSON(w, http.StatusOK, m.Status())
	})))
}
