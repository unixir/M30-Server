// Package access decides which movie-library folders a user may see. Admins see everything; everyone
// else only what an admin granted. The same Checker guards the web API, signed stream links, WebDAV and FTP.
package access

import (
	"database/sql"
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

type Grant struct {
	Path  string `json:"path"` // slash path inside the library; "" = the whole library
	Write bool   `json:"write"`
}

type Service struct {
	DB   *sql.DB
	Root string // movie library folder (for the admin's folder tree)
}

// Clean normalises a client path to "a/b" form with no leading slash and no "..".
func Clean(p string) string {
	return strings.Trim(path.Clean("/"+strings.ReplaceAll(p, "\\", "/")), "/")
}

// Checker answers questions for one user; it loads their grants once.
type Checker struct {
	admin  bool
	grants []Grant
}

func (s *Service) For(u *auth.User) *Checker {
	c := &Checker{admin: u.Admin}
	if !u.Admin {
		c.grants = s.Grants(u.ID)
	}
	return c
}

func (s *Service) Grants(userID int64) []Grant {
	out := []Grant{}
	rows, err := s.DB.Query(`SELECT path,write FROM grants WHERE user_id=? ORDER BY path`, userID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var g Grant
		_ = rows.Scan(&g.Path, &g.Write)
		out = append(out, g)
	}
	return out
}

// Set replaces all of a user's grants.
func (s *Service) Set(userID int64, grants []Grant) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM grants WHERE user_id=?`, userID); err != nil {
		return err
	}
	for _, g := range grants {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO grants(user_id,path,write) VALUES(?,?,?)`, userID, Clean(g.Path), g.Write); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func covers(g, rel string) bool { return g == "" || rel == g || strings.HasPrefix(rel, g+"/") }

// Can reports whether the user may read (or, with write, modify) rel.
func (c *Checker) Can(rel string, write bool) bool {
	if c.admin {
		return true
	}
	rel = Clean(rel)
	for _, g := range c.grants {
		if covers(g.Path, rel) && (g.Write || !write) {
			return true
		}
	}
	return false
}

// Visible is Can(read) plus the parent folders on the way to a grant, so FTP/WebDAV can walk down to it.
func (c *Checker) Visible(rel string) bool {
	rel = Clean(rel)
	if c.admin || rel == "" || c.Can(rel, false) {
		return true
	}
	for _, g := range c.grants {
		if strings.HasPrefix(g.Path, rel+"/") {
			return true
		}
	}
	return false
}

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
	mux.Handle("GET /api/access/tree", admin(s.tree))
	mux.Handle("GET /api/users/{id}/grants", admin(func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		httpx.JSON(w, 200, s.Grants(id))
	}))
	mux.Handle("PUT /api/users/{id}/grants", admin(func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		var b struct{ Grants []Grant }
		if !httpx.Read(w, r, &b) {
			return
		}
		if err := s.Set(id, b.Grants); err != nil {
			httpx.Error(w, 400, "unknown user")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// tree lists the library's folders and video files for the admin's checkbox tree.
func (s *Service) tree(w http.ResponseWriter, _ *http.Request) {
	type node struct {
		Path string `json:"path"`
		Dir  bool   `json:"dir"`
	}
	out := []node{}
	_ = filepath.WalkDir(s.Root, func(p string, de fs.DirEntry, err error) error {
		if err != nil || p == s.Root {
			return nil
		}
		if strings.HasPrefix(de.Name(), ".") || (de.IsDir() && de.Name() == "incoming") {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if de.IsDir() || isVideo(de.Name()) {
			rel, _ := filepath.Rel(s.Root, p)
			out = append(out, node{filepath.ToSlash(rel), de.IsDir()})
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path) })
	httpx.JSON(w, 200, out)
}

// shortcut: a duplicate of media.IsVideo's list (media imports access, so it can't be shared); keep in sync.
func isVideo(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mkv", ".mp4", ".avi", ".mov", ".m4v", ".webm", ".ts", ".wmv", ".flv", ".mpg", ".mpeg":
		return true
	}
	return false
}
