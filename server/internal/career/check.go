package career

import (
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

// The C# checker (server/cscheck: Roslyn, run with the .NET runtime) is built into ./cscheck by deploy.sh and the
// GitHub build. A build without it (no .NET SDK where it was built) answers that C# can't be checked.
//
//go:embed all:cscheck
var cscheckFS embed.FS

// CodeError is one compile error in an answer; Line counts from 1 in the code as written.
type CodeError struct {
	Line int    `json:"line"`
	Col  int    `json:"col"`
	Code string `json:"code"`
	Msg  string `json:"msg"`
}

var (
	csOnce sync.Once
	csDir  string
	csErr  error
	csMu   sync.Mutex // one check at a time: the compiler takes a few hundred MB on the phone
)

// checker writes the embedded checker to disk once per run of the server and returns its folder.
func (s *Service) checker() (string, error) {
	csOnce.Do(func() {
		sub, _ := fs.Sub(cscheckFS, "cscheck")
		if _, err := fs.Stat(sub, "cscheck.dll"); err != nil {
			csErr = errors.New("this build can't check C# (it was built without the .NET SDK)")
			return
		}
		csDir = filepath.Join(s.Dir, "cscheck")
		if err := os.RemoveAll(csDir); err != nil {
			csErr = err
			return
		}
		csErr = os.CopyFS(csDir, sub)
	})
	return csDir, csErr
}

// CheckCSharp compiles a C# answer and returns its errors (none = it compiles, apart from names it only assumes).
func (s *Service) CheckCSharp(ctx context.Context, code string) ([]CodeError, error) {
	dir, err := s.checker()
	if err != nil {
		return nil, err
	}
	csMu.Lock()
	defer csMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	dotnet := os.Getenv("M30_DOTNET")
	if dotnet == "" {
		dotnet = "dotnet"
	}
	cmd := exec.CommandContext(ctx, dotnet, filepath.Join(dir, "cscheck.dll"))
	cmd.Stdin = strings.NewReader(code)
	cmd.Env = append(os.Environ(), "DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_NOLOGO=1")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New("the .NET runtime isn't installed on the server, so C# can't be checked")
	}
	if err != nil {
		return nil, errors.New("the C# checker failed: " + clip(strings.TrimSpace(stderr.String()+" "+err.Error()), 300))
	}
	var errs []CodeError
	if err := json.Unmarshal(out, &errs); err != nil {
		return nil, errors.New("the C# checker gave an unreadable answer")
	}
	return errs, nil
}

func (s *Service) check(w http.ResponseWriter, r *http.Request) {
	var in struct{ Lang, Code string }
	if !httpx.Read(w, r, &in) {
		return
	}
	if in.Lang != "csharp" {
		httpx.Error(w, http.StatusBadRequest, "only C# is checked here; the page checks the other languages")
		return
	}
	if len(in.Code) > 20000 {
		httpx.Error(w, http.StatusBadRequest, "that answer is too long to check")
		return
	}
	errs, err := s.CheckCSharp(r.Context(), in.Code)
	if err != nil {
		httpx.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"errors": errs})
}
