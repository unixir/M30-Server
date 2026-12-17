package career

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/httpx"
	"m30cloud/internal/sandbox"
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

// RunResult is what running some C# gave: Errors if it didn't compile (then nothing ran).
type RunResult struct {
	Errors []CodeError `json:"errors,omitempty"`
	sandbox.Result
}

const (
	runLimit = 20 * time.Second // the program's own time; .NET and the compiler start in about 4 s more
	compiled = 113              // the tool's exit code for "didn't compile"
)

// runTimeout bounds the whole run: .NET and the compiler start in about 4 s, then the program gets the rest.
var runTimeout = runLimit + 15*time.Second

var (
	toolMu sync.Mutex
	csDir  string // where the tool was last unpacked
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

// exec runs the tool on code in the sandbox.
func (s *Service) exec(ctx context.Context, mode, code string) (sandbox.Result, error) {
	dir, err := s.tool()
	if err != nil {
		return sandbox.Result{}, err
	}
	dotnet, err := sandbox.Dotnet()
	if err != nil {
		return sandbox.Result{}, err
	}
	args := []string{filepath.Join(dir, "cscheck.dll")}
	if mode != "" {
		args = append(args, mode)
	}
	return sandbox.Run(ctx, sandbox.Opts{Timeout: runTimeout, Stdin: code, Env: []string{"DOTNET_GCHeapHardLimit=0x18000000"}}, dotnet, args...) // 384 MB
}

// CheckCSharp compiles a C# answer and returns its errors (none = it compiles, apart from names it only assumes).
func (s *Service) CheckCSharp(ctx context.Context, code string) ([]CodeError, error) {
	r, err := s.exec(ctx, "", code)
	if err != nil {
		return nil, err
	}
	var errs []CodeError
	if r.TimedOut || r.Exit != 0 || json.Unmarshal([]byte(r.Output), &errs) != nil {
		return nil, errors.New("the C# checker failed: " + clip(strings.TrimSpace(r.Output), 300))
	}
	return errs, nil
}

// RunCSharp compiles and runs C# as a script (top-level statements, methods, classes; a last bare expression's
// value is printed), sandboxed, with a time limit.
func (s *Service) RunCSharp(ctx context.Context, code string) (RunResult, error) {
	res, err := s.exec(ctx, "run", code)
	if err != nil {
		return RunResult{}, err
	}
	r := RunResult{Result: res}
	if res.Exit == compiled && json.Unmarshal([]byte(res.Output), &r.Errors) == nil {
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
