package career

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/httpx"
)

// The C# tool (server/cscheck: Roslyn, run with the .NET runtime) is built into ./cscheck by deploy.sh and the
// GitHub build. It checks answers and runs code. A build without it (no .NET SDK where it was built) says so.
//
//go:embed all:cscheck
var cscheckFS embed.FS

// CodeError is one compile error; Line counts from 1 in the code as written.
type CodeError struct {
	Line int    `json:"line"`
	Col  int    `json:"col"`
	Code string `json:"code"`
	Msg  string `json:"msg"`
}

// RunResult is what running some C# gave.
type RunResult struct {
	Errors   []CodeError `json:"errors,omitempty"` // it didn't compile; nothing ran
	Output   string      `json:"output"`           // what it printed (stdout and stderr, in order)
	Exit     int         `json:"exit"`
	TimedOut bool        `json:"timedOut"`
	Cut      bool        `json:"cut"` // Output stops at outputMax
	Ms       int64       `json:"ms"`
}

const (
	runLimit  = 20 * time.Second // the program's own time; .NET and the compiler start in about 4 s more
	outputMax = 64 << 10
	compiled  = 113 // the tool's exit code for "didn't compile"
)

// runTimeout bounds the whole run: .NET and the compiler start in about 4 s, then the program gets the rest.
var runTimeout = runLimit + 15*time.Second

var (
	toolMu sync.Mutex
	csDir  string     // where the tool was last unpacked
	csMu   sync.Mutex // one run at a time: the compiler takes a few hundred MB on the phone
)

// tool unpacks the embedded tool into s.ToolDir (again if it went missing) and returns its folder. That folder must
// be readable by the sandbox user and writable only by root (on the phone /var/lib/m30cloud, not /srv, which the
// sandbox can't read).
func (s *Service) tool() (string, error) {
	toolMu.Lock()
	defer toolMu.Unlock()
	dir := filepath.Join(s.ToolDir, "cscheck")
	if _, err := os.Stat(filepath.Join(dir, "cscheck.dll")); err == nil && dir == csDir {
		return dir, nil
	}
	sub, _ := fs.Sub(cscheckFS, "cscheck")
	if _, err := fs.Stat(sub, "cscheck.dll"); err != nil {
		return "", errors.New("this build has no C# tool (it was built without the .NET SDK)")
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.CopyFS(dir, sub); err != nil {
		return "", err
	}
	csDir = dir
	return dir, nil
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

// exec runs the tool on code, sandboxed (sandbox_linux.go), and returns its output and exit code.
func (s *Service) exec(ctx context.Context, mode, code string) (out []byte, exit int, timedOut, cut bool, err error) {
	dir, err := s.tool()
	if err != nil {
		return nil, 0, false, false, err
	}
	csMu.Lock()
	defer csMu.Unlock()
	dotnet := os.Getenv("M30_DOTNET")
	if dotnet == "" {
		dotnet = "dotnet"
	}
	if dotnet, err = exec.LookPath(dotnet); err != nil {
		return nil, 0, false, false, errors.New("the .NET runtime isn't installed on the server")
	}
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	args := []string{filepath.Join(dir, "cscheck.dll")}
	if mode != "" {
		args = append(args, mode)
	}
	cmd, done, err := sandboxed(ctx, dotnet, args...)
	if err != nil {
		return nil, 0, false, false, err
	}
	defer done()
	// Its own small environment: the server's holds keys the program must not see.
	cmd.Env = append(cmd.Env, "PATH=/usr/local/bin:/usr/bin:/bin", "DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_NOLOGO=1",
		"DOTNET_GCHeapHardLimit=0x18000000") // 384 MB
	cmd.Stdin = strings.NewReader(code)
	o := &capped{n: outputMax}
	cmd.Stdout, cmd.Stderr = o, o
	err = cmd.Run()
	if ctx.Err() != nil {
		return o.buf.Bytes(), -1, true, o.cut, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return o.buf.Bytes(), ee.ExitCode(), false, o.cut, nil
	}
	return o.buf.Bytes(), 0, false, o.cut, err
}

// CheckCSharp compiles a C# answer and returns its errors (none = it compiles, apart from names it only assumes).
func (s *Service) CheckCSharp(ctx context.Context, code string) ([]CodeError, error) {
	out, exit, timedOut, _, err := s.exec(ctx, "", code)
	if err != nil {
		return nil, err
	}
	var errs []CodeError
	if timedOut || exit != 0 || json.Unmarshal(out, &errs) != nil {
		return nil, errors.New("the C# checker failed: " + clip(strings.TrimSpace(string(out)), 300))
	}
	return errs, nil
}

// RunCSharp compiles and runs C# as a script (top-level statements, methods, classes; a last bare expression's
// value is printed), sandboxed, with a time limit.
func (s *Service) RunCSharp(ctx context.Context, code string) (RunResult, error) {
	start := time.Now()
	out, exit, timedOut, cut, err := s.exec(ctx, "run", code)
	if err != nil {
		return RunResult{}, err
	}
	r := RunResult{Output: string(out), Exit: exit, TimedOut: timedOut, Cut: cut, Ms: time.Since(start).Milliseconds()}
	if exit == compiled && json.Unmarshal(out, &r.Errors) == nil {
		r.Output = ""
	}
	return r, nil
}

func (s *Service) readCode(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in struct{ Lang, Code string }
	if !httpx.Read(w, r, &in) {
		return "", false
	}
	if in.Lang != "csharp" {
		httpx.Error(w, http.StatusBadRequest, "only C# is checked and run here; the page checks the other languages")
		return "", false
	}
	if len(in.Code) > 50000 {
		httpx.Error(w, http.StatusBadRequest, "that code is too long")
		return "", false
	}
	return in.Code, true
}

func (s *Service) check(w http.ResponseWriter, r *http.Request) {
	code, ok := s.readCode(w, r)
	if !ok {
		return
	}
	errs, err := s.CheckCSharp(r.Context(), code)
	if err != nil {
		httpx.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"errors": errs})
}

func (s *Service) run(w http.ResponseWriter, r *http.Request) {
	code, ok := s.readCode(w, r)
	if !ok {
		return
	}
	res, err := s.RunCSharp(r.Context(), code)
	if err != nil {
		httpx.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}
