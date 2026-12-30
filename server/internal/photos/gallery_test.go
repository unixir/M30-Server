package photos

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"m30cloud/internal/auth"
	"m30cloud/internal/drive"
	"m30cloud/internal/store"
)

// gallery is a server with two users, ann (1) and bob (2), and made-up files as photos.
type gallery struct {
	*Service
	t   *testing.T
	mux *http.ServeMux
}

func newGallery(t *testing.T) *gallery {
	data := t.TempDir()
	db, err := store.Open(filepath.Join(data, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	g := &gallery{New(db, data), t, http.NewServeMux()}
	for i, n := range []string{"ann", "bob"} {
		if _, err := db.Exec(`INSERT INTO users(id,name,hash,created) VALUES(?,?,'x',0)`, i+1, n); err != nil {
			t.Fatal(err)
		}
		drive.MakeHome(data, n)
	}
	g.Routes(g.mux, func(h http.Handler) http.Handler { return h })
	return g
}

func (g *gallery) file(user, rel string) string {
	return filepath.Join(drive.Home(g.Data, user), "photos", filepath.FromSlash(rel))
}

// put writes a made-up photo, scans, and returns its id.
func (g *gallery) put(user, rel, content string) (id int64) {
	g.t.Helper()
	p := g.file(user, rel)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		g.t.Fatal(err)
	}
	g.ScanAll()
	if err := g.DB.QueryRow(`SELECT p.id FROM photos p JOIN users u ON u.id=p.user_id WHERE u.name=? AND p.path=?`, user, rel).Scan(&id); err != nil {
		g.t.Fatal(rel, err)
	}
	return id
}

// do sends a request as ann or bob and returns the status and the body.
func (g *gallery) do(user, method, url, body string) (int, string) {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	u := &auth.User{ID: map[string]int64{"ann": 1, "bob": 2}[user], Name: user}
	w := httptest.NewRecorder()
	g.mux.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
	return w.Code, w.Body.String()
}

func TestListOnlyMine(t *testing.T) {
	g := newGallery(t)
	g.put("ann", "a.jpg", "one")
	g.put("ann", "copy/a.jpg", "one")
	g.put("bob", "b.jpg", "two")
	if code, body := g.do("ann", "GET", "/api/photos", ""); code != 200 || !strings.Contains(body, `"total":1`) || strings.Contains(body, "b.jpg") {
		t.Fatal(code, body)
	}
}
