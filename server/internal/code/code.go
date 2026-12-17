// Package code is the Code page: small .NET projects the owner writes in the app, built, run and tested on the
// phone in the sandbox. Sources live in Dir (under /srv: root-only). Each build copies them into Work/projects/<name>,
// a folder the sandbox user owns, where bin/ and obj/ stay between builds. So a program that wrecks its own folder
// never touches the sources, and the next build puts them back.
package code

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
	"m30cloud/internal/sandbox"
)

type Service struct {
	Dir  string // sources: Dir/<project>/<files>
	Work string // build folders and the NuGet cache: readable and writable by the sandbox user, outside /srv

	mu       sync.Mutex
	restored map[string]string // project -> hash of its project files at the last good restore
}

var (
	nameRe    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,39}$`) // also its C# namespace
	templates = map[string]bool{"console": true, "classlib": true, "xunit": true}
	actions   = map[string]string{"build": "build", "run": "run", "test": "test"}
)

const (
	maxFile  = 512 << 10
	maxFiles = 300
	limit    = 5 * time.Minute // per step: restore, then the build, run or test
)

func (s *Service) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	admin := func(h http.HandlerFunc) http.Handler {
		return req(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !auth.FromContext(r.Context()).Admin {
				httpx.Error(w, http.StatusForbidden, "admins only")
				return
			}
			h(w, r)
		}))
	}
	mux.Handle("GET /api/code", admin(s.list))
	mux.Handle("POST /api/code", admin(s.create))
	mux.Handle("DELETE /api/code/{name}", admin(s.project(s.remove)))
	mux.Handle("GET /api/code/{name}/files", admin(s.project(s.files)))
	mux.Handle("GET /api/code/{name}/file", admin(s.project(s.getFile)))
	mux.Handle("PUT /api/code/{name}/file", admin(s.project(s.putFile)))
	mux.Handle("DELETE /api/code/{name}/file", admin(s.project(s.delFile)))
	mux.Handle("POST /api/code/{name}/run", admin(s.project(s.run)))
}

// project checks the {name} in the URL names an existing project and passes its source folder on.
func (s *Service) project(h func(w http.ResponseWriter, r *http.Request, name, src string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		src := filepath.Join(s.Dir, name)
		if st, err := os.Stat(src); !nameRe.MatchString(name) || err != nil || !st.IsDir() {
			httpx.Error(w, http.StatusNotFound, "no such project")
			return
		}
		h(w, r, name, src)
	}
}

// relPath cleans a file path from the page: relative, slash-separated, inside the project, not build output.
func relPath(p string) (string, error) {
	p = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(p, "\\", "/")), "/")
	if p == "" {
		return "", errors.New("a file name is needed")
	}
	if top, _, _ := strings.Cut(p, "/"); top == "bin" || top == "obj" {
		return "", errors.New("bin/ and obj/ are build output: they aren't kept")
	}
	return p, nil
}

// sources lists a project's files (slash paths), skipping build output.
func sources(src string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "bin" || rel == "obj" {
				return filepath.SkipDir
			}
			return nil
		}
		out = append(out, rel)
		return nil
	})
	sort.Strings(out)
	return out, err
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	entries, _ := os.ReadDir(s.Dir)
	type project struct {
		Name    string    `json:"name"`
		Updated time.Time `json:"updated"`
	}
	out := []project{}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && e.IsDir() && nameRe.MatchString(e.Name()) {
			out = append(out, project{e.Name(), info.ModTime()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	httpx.JSON(w, http.StatusOK, out)
}

// create makes a project from a .NET template (dotnet new, in the sandbox) and keeps its sources.
func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Template string }
	if !httpx.Read(w, r, &in) {
		return
	}
	if !nameRe.MatchString(in.Name) || !templates[in.Template] {
		httpx.Error(w, http.StatusBadRequest, "a name of letters, digits and _ (starting with a letter), and a template: console, classlib or xunit")
		return
	}
	src := filepath.Join(s.Dir, in.Name)
	if _, err := os.Stat(src); err == nil {
		httpx.Error(w, http.StatusConflict, "there is already a project called "+in.Name)
		return
	}
	dotnet, err := sandbox.Dotnet()
	if err != nil {
		httpx.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	work := filepath.Join(s.Work, "projects", in.Name)
	if err := os.RemoveAll(work); err != nil {
		httpx.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := errors.Join(s.ready(), sandbox.Own(work)); err != nil {
		httpx.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	res, err := sandbox.Run(r.Context(), s.opts(work, false, ""), dotnet, "new", in.Template, "-n", in.Name, "-o", ".", "--no-restore")
	if err == nil && res.Exit != 0 {
		err = errors.New("dotnet new failed: " + strings.TrimSpace(res.Output))
	}
	if err == nil {
		err = copySources(work, src)
	}
	if err != nil {
		os.RemoveAll(src)
		httpx.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"name": in.Name})
}

func copySources(from, to string) error {
	files, err := sources(from)
	if err != nil {
		return err
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(from, f))
		if err != nil {
			return err
		}
		dst := filepath.Join(to, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request, name, src string) {
	if err := os.RemoveAll(src); err != nil {
		httpx.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	os.RemoveAll(filepath.Join(s.Work, "projects", name))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) files(w http.ResponseWriter, r *http.Request, name, src string) {
	files, err := sources(src)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Service) getFile(w http.ResponseWriter, r *http.Request, name, src string) {
	rel, err := relPath(r.URL.Query().Get("path"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	data, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(rel)))
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "no such file")
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"text": string(data)})
}

func (s *Service) putFile(w http.ResponseWriter, r *http.Request, name, src string) {
	var in struct{ Path, Text string }
	if !httpx.Read(w, r, &in) {
		return
	}
	rel, err := relPath(in.Path)
	if err == nil && len(in.Text) > maxFile {
		err = errors.New("that file is too big (512 KB at most)")
	}
	dst := filepath.Join(src, filepath.FromSlash(rel))
	if _, statErr := os.Stat(dst); err == nil && statErr != nil {
		if files, _ := sources(src); len(files) >= maxFiles {
			err = errors.New("a project can have 300 files at most")
		}
	}
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		httpx.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.WriteFile(dst, []byte(in.Text), 0o644); err != nil {
		httpx.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	now := time.Now()
	os.Chtimes(src, now, now) // the list puts recently edited projects first
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) delFile(w http.ResponseWriter, r *http.Request, name, src string) {
	rel, err := relPath(r.URL.Query().Get("path"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	p := filepath.Join(src, filepath.FromSlash(rel))
	if err := os.Remove(p); err != nil {
		httpx.Error(w, http.StatusNotFound, "no such file")
		return
	}
	for d := filepath.Dir(p); d != src && os.Remove(d) == nil; d = filepath.Dir(d) { // drop folders left empty
	}
	w.WriteHeader(http.StatusNoContent)
}

// sync makes the build folder's sources match the project's: changed files are written, deleted ones removed.
// bin/ and obj/ stay, so a rebuild takes seconds.
func (s *Service) sync(name, src string) (string, error) {
	work := filepath.Join(s.Work, "projects", name)
	if err := sandbox.Own(work); err != nil {
		return "", err
	}
	files, err := sources(src)
	if err != nil {
		return "", err
	}
	want := map[string]bool{}
	for _, f := range files {
		want[f] = true
		data, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(f)))
		if err != nil {
			return "", err
		}
		dst := filepath.Join(work, filepath.FromSlash(f))
		if old, err := os.ReadFile(dst); err == nil && bytes.Equal(old, data) {
			continue
		}
		os.Remove(dst) // it may be the program's own file (the sandbox user's), not writable by mode
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return "", err
		}
	}
	extra, err := sources(work) // anything else: deleted in the app, or written by the program
	if err != nil {
		return "", err
	}
	for _, f := range extra {
		if !want[f] {
			os.Remove(filepath.Join(work, filepath.FromSlash(f)))
		}
	}
	return work, nil
}

// projectHash covers what decides NuGet restore: project files, props/targets and nuget.config.
func projectHash(src string) string {
	files, _ := sources(src)
	h := sha256.New()
	for _, f := range files {
		base := strings.ToLower(path.Base(f))
		if strings.HasSuffix(base, "proj") || strings.HasSuffix(base, ".props") || strings.HasSuffix(base, ".targets") || base == "nuget.config" || base == "global.json" {
			data, _ := os.ReadFile(filepath.Join(src, filepath.FromSlash(f)))
			h.Write([]byte(f + "\x00"))
			h.Write(data)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ready makes the folders every dotnet call shares: the NuGet cache and the SDK's home.
func (s *Service) ready() error {
	return errors.Join(sandbox.Own(filepath.Join(s.Work, "nuget")), sandbox.Own(filepath.Join(s.Work, "home")))
}

func (s *Service) opts(dir string, net bool, stdin string) sandbox.Opts {
	return sandbox.Opts{Dir: dir, Net: net, Timeout: limit, Procs: 512, Stdin: stdin, Env: []string{
		"NUGET_PACKAGES=" + filepath.Join(s.Work, "nuget"),
		"DOTNET_CLI_HOME=" + filepath.Join(s.Work, "home"),             // kept, so the SDK's first-run setup happens once
		"MSBUILDDISABLENODEREUSE=1", "DOTNET_CLI_USE_MSBUILD_SERVER=0", // nothing stays running after a build
		"DOTNET_GCHeapHardLimit=0x40000000", // 1 GB per .NET process, so a runaway program can't take the phone's memory
	}}
}

// Step is one part of a run: "restore" (shown only when it failed), then the action.
type Step struct {
	Step string `json:"step"`
	sandbox.Result
}

// Run restores packages if the project files changed (the only step with network), then builds, runs or tests it.
func (s *Service) Run(ctx context.Context, name, src, action, input string) (Step, error) {
	dotnet, err := sandbox.Dotnet()
	if err != nil {
		return Step{}, err
	}
	if err := s.ready(); err != nil {
		return Step{}, err
	}
	work, err := s.sync(name, src)
	if err != nil {
		return Step{}, err
	}
	hash := projectHash(src)
	s.mu.Lock()
	fresh := s.restored[name] == hash
	s.mu.Unlock()
	if _, err := os.Stat(filepath.Join(work, "obj", "project.assets.json")); !fresh || err != nil {
		res, err := sandbox.Run(ctx, s.opts(work, true, ""), dotnet, "restore", "-nodeReuse:false")
		if err != nil || res.Exit != 0 || res.TimedOut {
			return Step{"restore", tidy(res, work)}, err
		}
		s.mu.Lock()
		if s.restored == nil {
			s.restored = map[string]string{}
		}
		s.restored[name] = hash
		s.mu.Unlock()
	}
	args := []string{actions[action], "--no-restore", "-nodeReuse:false", "-p:UseSharedCompilation=false", "-clp:NoSummary", "-v", "q"}
	if action == "run" {
		args = []string{"run", "--no-restore", "--property:UseSharedCompilation=false", "-v", "q"} // the build's own output stays quiet
	}
	res, err := sandbox.Run(ctx, s.opts(work, false, input), dotnet, args...)
	return Step{action, tidy(res, work)}, err
}

var projectTag = regexp.MustCompile(` \[[^\]\n]*proj\]`) // " [/…/Demo.csproj]" after every MSBuild message

// tidy makes build messages read "Program.cs(2,1): error CS8803 …": paths relative to the project, no project tag.
func tidy(r sandbox.Result, work string) sandbox.Result {
	r.Output = projectTag.ReplaceAllString(strings.ReplaceAll(r.Output, work+string(filepath.Separator), ""), "")
	return r
}

func (s *Service) run(w http.ResponseWriter, r *http.Request, name, src string) {
	var in struct{ Action, Input string }
	if !httpx.Read(w, r, &in) {
		return
	}
	if actions[in.Action] == "" {
		httpx.Error(w, http.StatusBadRequest, "action is build, run or test")
		return
	}
	step, err := s.Run(r.Context(), name, src, in.Action, in.Input)
	if err != nil {
		httpx.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	httpx.JSON(w, http.StatusOK, step)
}
