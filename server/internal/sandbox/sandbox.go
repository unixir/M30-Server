// Package sandbox runs code the owner writes in the app (Career's Run, the Code page) away from the server's data:
// as its own user with no network, under time and resource limits (sandbox_linux.go).
package sandbox

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type Opts struct {
	Dir     string        // working folder, made with Own; "" = a fresh folder removed afterwards
	Net     bool          // may use the network: only for NuGet restore, never for running code
	Timeout time.Duration // for the whole run; then everything it started is killed
	Procs   int           // processes and threads; 0 = 128
	Env     []string
	Stdin   string
}

type Result struct {
	Output   string `json:"output"` // stdout and stderr, in order
	Exit     int    `json:"exit"`
	TimedOut bool   `json:"timedOut"`
	Cut      bool   `json:"cut"` // Output stops at OutputMax
	Ms       int64  `json:"ms"`
}

const OutputMax = 64 << 10

var mu sync.Mutex // one run at a time: the phone's memory, and the cleanup kills everything the sandbox user runs

// Dotnet is the .NET host: $M30_DOTNET or dotnet on PATH.
func Dotnet() (string, error) {
	p, err := exec.LookPath(cmp.Or(os.Getenv("M30_DOTNET"), "dotnet"))
	if err != nil {
		return "", errors.New("the .NET runtime isn't installed on the server")
	}
	return p, nil
}

// Python is the Python interpreter: $M30_PYTHON or python3 on PATH.
func Python() (string, error) {
	p, err := exec.LookPath(cmp.Or(os.Getenv("M30_PYTHON"), "python3"))
	if err != nil {
		return "", errors.New("Python isn't installed on the server")
	}
	return p, nil
}

// Run runs name with args in the sandbox and returns what it printed. A non-zero exit or a timeout is a Result,
// not an error; errors mean it couldn't be run.
func Run(ctx context.Context, o Opts, name string, args ...string) (Result, error) {
	mu.Lock()
	defer mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	home, err := os.MkdirTemp("", "sandbox-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(home)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = cmp.Or(o.Dir, home)
	cmd.Env = env(home, o)
	cmd.Stdin = strings.NewReader(o.Stdin)
	out := &capped{n: OutputMax}
	cmd.Stdout, cmd.Stderr = out, out
	done, err := confine(cmd, home, o)
	if err != nil {
		return Result{}, err
	}
	defer done()
	start := time.Now()
	err = cmd.Run()
	r := Result{Output: out.buf.String(), Cut: out.cut, Ms: time.Since(start).Milliseconds()}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		r.TimedOut, r.Exit = true, -1
		return r, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		r.Exit = ee.ExitCode()
		return r, nil
	}
	return r, err
}

// env is a run's own small environment: the server's holds keys the code must not see.
func env(home string, o Opts) []string {
	return append([]string{"HOME=" + home, "TMPDIR=" + home, "DOTNET_CLI_HOME=" + home, "PATH=/usr/local/bin:/usr/bin:/bin",
		"DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_NOLOGO=1", "DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1",
		"DOTNET_SKIP_WORKLOAD_INTEGRITY_CHECK=1", "DOTNET_CLI_WORKLOAD_UPDATE_NOTIFY_DISABLE=1"}, o.Env...) // the SDK folder is root's: it can't write there
}

// capped keeps the first n bytes written to it.
type capped struct {
	buf bytes.Buffer
	n   int
	cut bool
}

func (c *capped) Write(p []byte) (int, error) {
	n, room := len(p), c.n-c.buf.Len()
	if n > room {
		c.cut, p = true, p[:max(room, 0)]
	}
	c.buf.Write(p)
	return n, nil // the rest is dropped, not refused: a short write would stop the copy and block the program
}
