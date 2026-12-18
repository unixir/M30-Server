package pycoach

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"m30cloud/internal/httpx"
	"m30cloud/internal/sandbox"
)

const (
	maxCode  = 50000
	runLimit = 15 * time.Second
)

// SyntaxError is one compile error; Line counts from 1 in the code as written.
type SyntaxError struct {
	Line int    `json:"line"`
	Col  int    `json:"col"`
	Code string `json:"code"`
	Msg  string `json:"msg"`
}

func checkSize(code string) error {
	if len(code) > maxCode {
		return errors.New("that code is too long")
	}
	if strings.ContainsRune(code, 0) {
		return errors.New("that code has a NUL character in it")
	}
	return nil
}

// exec runs Python source in the sandbox (no network, own user, time and resource limits), stdin as given.
func (s *Service) exec(ctx context.Context, code, stdin string) (sandbox.Result, error) {
	if s.Exec != nil {
		return s.Exec(ctx, code, stdin)
	}
	py, err := sandbox.Python()
	if err != nil {
		return sandbox.Result{}, err
	}
	// -I: no PYTHON* variables, no user site, the folder isn't on the path. The code is the -c argument, so input() reads stdin.
	return sandbox.Run(ctx, sandbox.Opts{Timeout: runLimit, Stdin: stdin, Env: []string{"PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1"}}, py, "-I", "-X", "utf8", "-c", code)
}

// The checker compiles the code without running it: it catches syntax and scope errors like a return outside a function.
const checkScript = `import json, sys
src = sys.stdin.read()
try:
    compile(src, "answer", "exec")
    print("[]")
except SyntaxError as e:
    print(json.dumps([{"line": e.lineno or 1, "col": e.offset or 1, "code": "syntax", "msg": e.msg}]))
`

func (s *Service) Check(ctx context.Context, code string) ([]SyntaxError, error) {
	if err := checkSize(code); err != nil {
		return nil, err
	}
	r, err := s.exec(ctx, checkScript, code)
	if err != nil {
		return nil, err
	}
	var errs []SyntaxError
	if r.TimedOut || r.Exit != 0 || json.Unmarshal([]byte(r.Output), &errs) != nil {
		return nil, errors.New("the Python checker failed: " + strings.TrimSpace(r.Output))
	}
	return errs, nil
}

func (s *Service) readCode(w http.ResponseWriter, r *http.Request) (code, stdin string, ok bool) {
	var in struct{ Code, Stdin string }
	if !httpx.Read(w, r, &in) {
		return "", "", false
	}
	if err := checkSize(in.Code); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return "", "", false
	}
	return in.Code, in.Stdin, true
}

func (s *Service) check(w http.ResponseWriter, r *http.Request) {
	code, _, ok := s.readCode(w, r)
	if !ok {
		return
	}
	errs, err := s.Check(r.Context(), code)
	if err != nil {
		httpx.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"errors": errs})
}

// run is "Try it": the code as written, its output back. Nothing is marked.
func (s *Service) run(w http.ResponseWriter, r *http.Request) {
	code, stdin, ok := s.readCode(w, r)
	if !ok {
		return
	}
	res, err := s.exec(r.Context(), code, stdin)
	if err != nil {
		httpx.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}
