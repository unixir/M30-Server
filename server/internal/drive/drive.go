// Package drive is the per-user file manager: list, upload, download, move, trash, search.
package drive

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

// SafeJoin maps a client-supplied slash path onto root, refusing anything that escapes it.
func SafeJoin(root, rel string) (string, error) {
	clean := path.Clean("/" + strings.ReplaceAll(rel, "\\", "/"))
	full := filepath.Join(root, filepath.FromSlash(clean))
	if full != filepath.Clean(root) && !strings.HasPrefix(full, filepath.Clean(root)+string(filepath.Separator)) {
		return "", errors.New("path outside root")
	}
	return full, nil
}

// Home is a user's root folder; it holds drive/, photos/ and .trash/.
func Home(data, user string) string { return filepath.Join(data, "users", user) }

// MakeHome creates the standard folders for a new user.
func MakeHome(data, user string) {
	for _, d := range []string{"drive", "photos", ".trash", ".uploads"} {
		_ = os.MkdirAll(filepath.Join(Home(data, user), d), 0o755)
	}
}

type Handler struct {
	Data     string
	OnChange func(user, rel string) // notified after uploads/moves (photo indexer)
	finish   sync.Mutex             // one upload at a time picks its final name
}

func (h *Handler) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/files", req(http.HandlerFunc(h.list)))
	mux.Handle("GET /api/files/download", req(http.HandlerFunc(h.download)))
	mux.Handle("GET /api/files/search", req(http.HandlerFunc(h.search)))
	mux.Handle("POST /api/files/mkdir", req(http.HandlerFunc(h.mkdir)))
	mux.Handle("POST /api/files/move", req(http.HandlerFunc(h.move)))
	mux.Handle("POST /api/files/delete", req(http.HandlerFunc(h.delete)))
	mux.Handle("POST /api/files/trash/empty", req(http.HandlerFunc(h.emptyTrash)))
	mux.Handle("PUT /api/files/upload", req(http.HandlerFunc(h.upload)))
	mux.Handle("DELETE /api/files/upload", req(http.HandlerFunc(h.cancelUpload)))
}

type Entry struct {
	Name  string `json:"name"`
	Dir   bool   `json:"dir"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

func (h *Handler) resolve(w http.ResponseWriter, r *http.Request, rel string) (string, bool) {
	p, err := SafeJoin(Home(h.Data, auth.FromContext(r.Context()).Name), rel)
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return "", false
	}
	return p, true
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	dir, ok := h.resolve(w, r, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		httpx.Error(w, 404, "folder not found")
		return
	}
	out := []Entry{}
	for _, de := range des {
		if strings.HasPrefix(de.Name(), ".") {
			continue
		}
		if info, err := de.Info(); err == nil {
			out = append(out, Entry{de.Name(), de.IsDir(), info.Size(), info.ModTime().Unix()})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	httpx.JSON(w, 200, out)
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	p, ok := h.resolve(w, r, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	ServeFile(w, r, p, r.URL.Query().Get("inline") == "1")
}

// ServeFile streams a file with Range support (seeking in video players).
func ServeFile(w http.ResponseWriter, r *http.Request, p string, inline bool) {
	f, err := os.Open(p)
	if err != nil {
		httpx.Error(w, 404, "file not found")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		httpx.Error(w, 404, "file not found")
		return
	}
	disp := "attachment"
	if inline {
		disp = "inline"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename*=UTF-8''%s", disp, urlPathEscape(info.Name())))
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func urlPathEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if len(q) < 2 {
		httpx.JSON(w, 200, []any{})
		return
	}
	root := Home(h.Data, auth.FromContext(r.Context()).Name)
	type hit struct {
		Entry
		Path string `json:"path"`
	}
	out := []hit{}
	_ = filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if len(out) >= 200 {
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if strings.HasPrefix(de.Name(), ".") && p != root {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if p != root && strings.Contains(strings.ToLower(de.Name()), q) {
			if info, err := de.Info(); err == nil {
				rel, _ := filepath.Rel(root, p)
				out = append(out, hit{Entry{de.Name(), de.IsDir(), info.Size(), info.ModTime().Unix()}, filepath.ToSlash(rel)})
			}
		}
		return nil
	})
	httpx.JSON(w, 200, out)
}

func (h *Handler) mkdir(w http.ResponseWriter, r *http.Request) {
	var b struct{ Path string }
	if !httpx.Read(w, r, &b) {
		return
	}
	p, ok := h.resolve(w, r, b.Path)
	if !ok {
		return
	}
	if err := os.MkdirAll(p, 0o755); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) move(w http.ResponseWriter, r *http.Request) {
	var b struct{ From, To string }
	if !httpx.Read(w, r, &b) {
		return
	}
	from, ok := h.resolve(w, r, b.From)
	if !ok {
		return
	}
	to, ok := h.resolve(w, r, b.To)
	if !ok {
		return
	}
	home := Home(h.Data, auth.FromContext(r.Context()).Name)
	if from == home || to == home {
		httpx.Error(w, 400, "cannot move the home folder")
		return
	}
	if _, err := os.Stat(to); err == nil {
		httpx.Error(w, 409, "destination already exists")
		return
	}
	if err := os.Rename(from, to); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	h.changed(r, b.To)
	w.WriteHeader(http.StatusNoContent)
}

// delete moves items into .trash; nothing is destroyed until the trash is emptied.
func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	var b struct{ Paths []string }
	if !httpx.Read(w, r, &b) {
		return
	}
	home := Home(h.Data, auth.FromContext(r.Context()).Name)
	for _, rel := range b.Paths {
		p, ok := h.resolve(w, r, rel)
		if !ok {
			return
		}
		if p == home || filepath.Dir(p) == home {
			httpx.Error(w, 400, "cannot delete a top-level folder")
			return
		}
		dst := filepath.Join(home, ".trash", fmt.Sprintf("%d_%s", time.Now().UnixNano(), filepath.Base(p)))
		if err := os.Rename(p, dst); err != nil {
			httpx.Error(w, 500, err.Error())
			return
		}
		h.changed(r, rel)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) emptyTrash(w http.ResponseWriter, r *http.Request) {
	trash := filepath.Join(Home(h.Data, auth.FromContext(r.Context()).Name), ".trash")
	des, _ := os.ReadDir(trash)
	for _, de := range des {
		_ = os.RemoveAll(filepath.Join(trash, de.Name()))
	}
	w.WriteHeader(http.StatusNoContent)
}

// upload takes the file in chunks: PUT ?path=x&offset=N (body = bytes), last chunk adds &final=1.
// &id=x tells uploads of the same name apart, for example from two phones at once.
// A retried chunk simply rewrites the same offset, so flaky mobile connections can resume.
func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	dst, ok := h.resolve(w, r, q.Get("path"))
	if !ok {
		return
	}
	offset, err := strconv.ParseInt(q.Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		httpx.Error(w, 400, "bad offset")
		return
	}
	home := Home(h.Data, auth.FromContext(r.Context()).Name)
	rel, _ := filepath.Rel(home, dst)
	part, ok := partFile(home, rel, q.Get("id"))
	if !ok {
		httpx.Error(w, 400, "bad id")
		return
	}
	if offset == 0 {
		_ = os.Remove(part)
	}
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	info, _ := f.Stat()
	if offset > info.Size() {
		f.Close()
		httpx.JSON(w, 409, map[string]int64{"offset": info.Size()}) // tell client where to resume
		return
	}
	if _, err := f.Seek(offset, io.SeekStart); err == nil {
		_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, 64<<20))
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		httpx.Error(w, 500, "write failed: "+err.Error())
		return
	}
	if q.Get("final") == "1" {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
			h.finish.Lock()
			err = os.Rename(part, uniquePath(dst))
			h.finish.Unlock()
		}
		if err != nil {
			httpx.Error(w, 500, err.Error())
			return
		}
		h.changed(r, rel)
	}
	w.WriteHeader(http.StatusNoContent)
}

var uploadID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// partFile is where the pieces of an unfinished upload are collected. A page from before ids existed sends none.
func partFile(home, rel, id string) (string, bool) {
	name := strings.ReplaceAll(filepath.ToSlash(rel), "/", "__")
	if id != "" {
		name = id
	}
	return filepath.Join(home, ".uploads", name+".part"), id == "" || uploadID.MatchString(id)
}

// cancelUpload throws away the pieces of an unfinished upload; a finished file stays.
func (h *Handler) cancelUpload(w http.ResponseWriter, r *http.Request) {
	dst, ok := h.resolve(w, r, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	home := Home(h.Data, auth.FromContext(r.Context()).Name)
	rel, _ := filepath.Rel(home, dst)
	part, ok := partFile(home, rel, r.URL.Query().Get("id"))
	if !ok {
		httpx.Error(w, 400, "bad id")
		return
	}
	if err := os.Remove(part); err != nil && !os.IsNotExist(err) {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// uniquePath appends " (2)", " (3)"… so an upload never overwrites an existing file.
func uniquePath(p string) string {
	if _, err := os.Stat(p); err != nil {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		c := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(c); err != nil {
			return c
		}
	}
}

func (h *Handler) changed(r *http.Request, rel string) {
	if h.OnChange != nil {
		h.OnChange(auth.FromContext(r.Context()).Name, filepath.ToSlash(rel))
	}
}
