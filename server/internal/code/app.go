package code

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"m30cloud/internal/httpx"
	"m30cloud/internal/sandbox"
)

// Start keeps a web API running (one at a time, up to appLimit) in a network of its own that holds only localhost,
// and Send passes it the requests of the project's .http files: the server dials into that network for them.

const (
	appLimit = time.Hour
	maxBody  = 1 << 20
)

type app struct {
	name    string
	started time.Time
	*sandbox.App
}

func (s *Service) current() *app {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.app
}

// stopApp stops the running app; only if it is name's when name isn't "".
func (s *Service) stopApp(name string) {
	s.mu.Lock()
	a := s.app
	if a != nil && (name == "" || a.name == name) {
		s.app = nil
	} else {
		a = nil
	}
	s.mu.Unlock()
	if a != nil {
		a.Stop()
	}
}

// Start builds the project (for Python: the syntax check and packages), then starts it and returns at once. A
// failed build comes back as its Step and nothing is started.
func (s *Service) Start(ctx context.Context, name, src, project string) (Step, error) {
	s.stopApp("")
	files, err := sources(src)
	if err != nil {
		return Step{}, err
	}
	work := filepath.Join(s.Work, "projects", name)
	var o sandbox.Opts
	var cmd []string
	if isPython(files) {
		entry, err := pyEntry(files, project)
		if err != nil {
			return Step{"start", sandbox.Result{Output: err.Error(), Exit: -1}}, nil
		}
		if st, err := s.Run(ctx, name, src, "build", "", ""); err != nil || st.Exit != 0 || st.TimedOut {
			return st, err
		}
		py, err := sandbox.Python()
		if err != nil {
			return Step{}, err
		}
		if req, _ := os.ReadFile(filepath.Join(src, "requirements.txt")); hasPackages(req) {
			py = filepath.Join(work, ".venv", "bin", "python")
		}
		o, cmd = s.pyOpts(work, false, ""), []string{py, entry}
	} else {
		what, err := target(src, "run", project)
		if err != nil {
			return Step{"start", sandbox.Result{Output: err.Error(), Exit: -1}}, nil
		}
		if st, err := s.Run(ctx, name, src, "build", what, ""); err != nil || st.Exit != 0 || st.TimedOut {
			return st, err
		}
		dotnet, err := sandbox.Dotnet()
		if err != nil {
			return Step{}, err
		}
		// dotnet run uses launchSettings.json, so the app listens where the project's .http file expects it.
		o, cmd = s.opts(work, false, ""), []string{dotnet, "run", "--project", what, "--no-build", "--no-restore"}
	}
	o.Timeout = appLimit
	a, err := sandbox.Start(o, cmd[0], cmd[1:]...)
	if err != nil {
		return Step{}, err
	}
	s.mu.Lock()
	s.app = &app{name, time.Now(), a}
	s.mu.Unlock()
	return Step{"start", sandbox.Result{}}, nil
}

func (s *Service) start(w http.ResponseWriter, r *http.Request, name, src string) {
	var in struct{ Project string }
	if !httpx.Read(w, r, &in) {
		return
	}
	step, err := s.Start(r.Context(), name, src, in.Project)
	if err != nil {
		httpx.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	httpx.JSON(w, http.StatusOK, step)
}

func (s *Service) stop(w http.ResponseWriter, r *http.Request, name, src string) {
	s.stopApp(name)
	w.WriteHeader(http.StatusNoContent)
}

// appState says what the running app is doing; Other names another project's app.
func (s *Service) appState(w http.ResponseWriter, r *http.Request, name, src string) {
	type state struct {
		Running bool   `json:"running"`
		Exit    int    `json:"exit"`
		Log     string `json:"log"`
		Cut     bool   `json:"cut"`
		Since   string `json:"since,omitempty"`
		Other   string `json:"other,omitempty"`
	}
	a := s.current()
	switch {
	case a == nil:
		httpx.JSON(w, http.StatusOK, state{})
	case a.name != name:
		httpx.JSON(w, http.StatusOK, state{Other: a.name})
	default:
		log, cut := a.Log()
		httpx.JSON(w, http.StatusOK, state{Running: a.Running(), Exit: a.Exit(), Log: log, Cut: cut, Since: a.started.UTC().Format(time.RFC3339)})
	}
}

var methodRe = regexp.MustCompile(`^[A-Z]{3,7}$`)

// send passes one request from a .http file to the running app. Only localhost URLs: that is all its network has.
func (s *Service) send(w http.ResponseWriter, r *http.Request, name, src string) {
	var in struct {
		Method, URL, Body string
		Headers           [][2]string
	}
	if !httpx.Read(w, r, &in) {
		return
	}
	a := s.current()
	if a == nil || a.name != name || !a.Running() {
		httpx.Error(w, http.StatusConflict, "the app isn't running: press Start first")
		return
	}
	u, err := url.Parse(in.URL)
	if err != nil || u.Scheme != "http" || u.Host == "" || !methodRe.MatchString(in.Method) {
		httpx.Error(w, http.StatusBadRequest, "a request is METHOD http://localhost:PORT/path (https isn't served here: use the http address)")
		return
	}
	host := u.Hostname()
	if host == "localhost" {
		host = "127.0.0.1"
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		httpx.Error(w, http.StatusBadRequest, "only localhost: the app runs on the phone in a network of its own")
		return
	}
	addr := net.JoinHostPort(host, cmpPort(u.Port()))
	client := &http.Client{
		Timeout:       30 * time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return a.Dial(ctx, addr) }},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, // show the redirect, like REST clients
	}
	req, err := http.NewRequestWithContext(r.Context(), in.Method, u.String(), strings.NewReader(in.Body))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	for _, h := range in.Headers {
		req.Header.Add(h[0], h[1])
	}
	t := time.Now()
	res, err := client.Do(req)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, context.DeadlineExceeded) {
			msg = "no answer in 30 s"
		} else if strings.Contains(msg, "connection refused") {
			msg = "nothing listens on " + addr + " yet: is the app still starting, or does it listen on another port? (see the App log)"
		}
		httpx.Error(w, http.StatusBadGateway, msg)
		return
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	headers := [][2]string{}
	for k, vs := range res.Header {
		for _, v := range vs {
			headers = append(headers, [2]string{k, v})
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"status": res.StatusCode, "statusText": http.StatusText(res.StatusCode), "headers": headers,
		"body": string(body[:min(len(body), maxBody)]), "cut": len(body) > maxBody, "ms": time.Since(t).Milliseconds(),
	})
}

func cmpPort(p string) string {
	if p == "" {
		return "80"
	}
	return p
}
