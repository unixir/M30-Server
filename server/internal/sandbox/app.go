package sandbox

import (
	"cmp"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"sync"
	"time"
)

// App is a program that keeps running, such as a web API, started with Start. On Linux it runs in a network of its
// own that holds only localhost: it may listen on any port, Dial reaches it, and it can reach nothing else.
type App struct {
	cmd  *exec.Cmd
	log  tail
	home string
	ns   netns
	done chan struct{} // closed when its first process exits
	exit int
	once sync.Once
	stop *time.Timer
}

// Start starts name with args in the sandbox and returns at once; the app is stopped after o.Timeout.
func Start(o Opts, name string, args ...string) (*App, error) {
	mu.Lock() // not while a run is being set up or cleaned up
	defer mu.Unlock()
	home, err := os.MkdirTemp("", "sandbox-")
	if err != nil {
		return nil, err
	}
	a := &App{home: home, done: make(chan struct{}), exit: -1, log: tail{n: OutputMax}}
	a.cmd = exec.Command(name, args...)
	a.cmd.Dir = cmp.Or(o.Dir, home)
	a.cmd.Env = env(home, o)
	a.cmd.Stdout, a.cmd.Stderr = &a.log, &a.log
	o.Net = true // sockets are allowed: its network has nothing in it but itself
	if _, err := confine(a.cmd, home, o); err != nil {
		os.RemoveAll(home)
		return nil, err
	}
	a.cmd.Cancel = nil // no context: Stop kills it
	if err := a.start(); err != nil {
		os.RemoveAll(home)
		return nil, err
	}
	go func() {
		err := a.cmd.Wait()
		var ee *exec.ExitError
		if a.exit = 0; errors.As(err, &ee) {
			a.exit = ee.ExitCode()
		}
		close(a.done)
	}()
	a.stop = time.AfterFunc(o.Timeout, a.Stop)
	return a, nil
}

// Running says the app's first process hasn't exited.
func (a *App) Running() bool {
	select {
	case <-a.done:
		return false
	default:
		return true
	}
}

// Exit is the app's exit code once it stopped (-1 if killed).
func (a *App) Exit() int {
	if a.Running() {
		return 0
	}
	return a.exit
}

// Log is the last OutputMax bytes it printed, and whether earlier output was dropped.
func (a *App) Log() (string, bool) { return a.log.String() }

// Dial connects to addr ("127.0.0.1:5000") as the app sees it.
func (a *App) Dial(ctx context.Context, addr string) (net.Conn, error) { return a.dial(ctx, addr) }

// Stop kills everything the app started and removes its home folder.
func (a *App) Stop() {
	a.once.Do(func() {
		a.stop.Stop()
		mu.Lock()
		a.kill()
		mu.Unlock()
		select {
		case <-a.done:
		case <-time.After(5 * time.Second):
		}
		a.ns.close()
		os.RemoveAll(a.home)
	})
}

// tail keeps the last n bytes written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
	n   int
	cut bool
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.buf = append(t.buf, p...); len(t.buf) > 2*t.n {
		t.buf, t.cut = append([]byte(nil), t.buf[len(t.buf)-t.n:]...), true
	}
	return len(p), nil
}

func (t *tail) String() (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.buf) > t.n {
		return string(t.buf[len(t.buf)-t.n:]), true
	}
	return string(t.buf), t.cut
}
