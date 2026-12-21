package stocks

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

const tokenKey = "CLAUDE_CODE_OAUTH_TOKEN="

// SetClaudeToken writes the Claude Code subscription token into the job hunter's .env (replacing any old line, keeping
// the others). Every Claude call reads it per call, so it takes effect at once; the job hunter daemon picks it up when
// it next reads its .env.
func SetClaudeToken(dir, token string) error {
	token = strings.TrimSpace(token)
	if dir == "" {
		return errors.New("no job hunter folder is configured (M30_JOBHUNTER_DIR)")
	}
	if len(token) < 20 || strings.ContainsAny(token, " \t\r\n\"'") {
		return errors.New("that doesn't look like a token (run `claude setup-token` and paste the whole value)")
	}
	p := filepath.Join(dir, ".env")
	var keep []string
	if b, err := os.ReadFile(p); err == nil {
		for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(l), tokenKey) {
				keep = append(keep, l)
			}
		}
	}
	keep = append(keep, tokenKey+token)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(keep, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// TokenRoutes: GET /api/claude/token says whether a token is set (and its last 4 characters, never the whole);
// PUT /api/claude/token {token} replaces it. Admins only.
func TokenRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler, dir string) {
	admin := func(h http.HandlerFunc) http.Handler {
		return req(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !auth.FromContext(r.Context()).Admin {
				httpx.Error(w, http.StatusForbidden, "admins only")
				return
			}
			h(w, r)
		}))
	}
	status := func(w http.ResponseWriter) {
		_, tok, err := ClaudeCLI(dir)
		out := map[string]any{"set": err == nil}
		if err == nil && len(tok) > 4 {
			out["tail"] = tok[len(tok)-4:]
		}
		httpx.JSON(w, http.StatusOK, out)
	}
	mux.Handle("GET /api/claude/token", admin(func(w http.ResponseWriter, r *http.Request) { status(w) }))
	mux.Handle("PUT /api/claude/token", admin(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Token string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
			httpx.Error(w, http.StatusBadRequest, "bad request")
			return
		}
		if err := SetClaudeToken(dir, in.Token); err != nil {
			httpx.Error(w, http.StatusBadRequest, err.Error())
			return
		}
		status(w)
	}))
}
