package access

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/net/webdav"

	"m30cloud/internal/auth"
	"m30cloud/internal/store"
)

type env struct {
	s               *Service
	root            string
	admin, alice, g *auth.User // alice: read Open/ + Mixed/Y.mp4 ; g: guest with no grants
}

func setup(t *testing.T) *env {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	root := t.TempDir()
	for rel, body := range map[string]string{"Open/A.mp4": "aaa", "Secret/B.mp4": "bbb", "Mixed/Y.mp4": "yyy", "Mixed/Z.mp4": "zzz"} {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(body), 0o644)
	}
	add := func(name string, admin, guest bool) *auth.User {
		res, err := db.Exec(`INSERT INTO users(name,hash,admin,guest,created) VALUES(?,?,?,?,0)`, name, "x", admin, guest)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return &auth.User{ID: id, Name: name, Admin: admin, Guest: guest}
	}
	e := &env{s: &Service{DB: db, Root: root}, root: root}
	e.admin, e.alice, e.g = add("admin", true, false), add("alice", false, false), add("gina", false, true)
	if err := e.s.Set(e.alice.ID, []Grant{{Path: "Open"}, {Path: "/Mixed/Y.mp4"}}); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestChecker(t *testing.T) {
	e := setup(t)
	a, adm, g := e.s.For(e.alice), e.s.For(e.admin), e.s.For(e.g)
	for _, c := range []struct {
		name string
		chk  *Checker
		rel  string
		want bool
	}{
		{"granted folder", a, "Open", true}, {"file inside", a, "Open/A.mp4", true},
		{"single granted file", a, "Mixed/Y.mp4", true}, {"sibling of granted file", a, "Mixed/Z.mp4", false},
		{"other folder", a, "Secret/B.mp4", false}, {"library root", a, "", false},
		{"prefix lookalike", a, "OpenX/A.mp4", false}, {"dot-dot escape", a, "Open/../Secret/B.mp4", false},
		{"admin anything", adm, "Secret/B.mp4", true}, {"guest nothing", g, "Open/A.mp4", false},
	} {
		if got := c.chk.Can(c.rel, false); got != c.want {
			t.Errorf("%s: Can(%q)=%v want %v", c.name, c.rel, got, c.want)
		}
	}
	if a.Can("Open/A.mp4", true) {
		t.Error("read-only grant allows writing")
	}
	_ = e.s.Set(e.alice.ID, []Grant{{Path: "Open", Write: true}})
	if !e.s.For(e.alice).Can("Open/A.mp4", true) {
		t.Error("read-write grant refuses writing")
	}
}

func names(infos []os.FileInfo) string {
	var n []string
	for _, i := range infos {
		n = append(n, i.Name())
	}
	sort.Strings(n)
	return strings.Join(n, ",")
}

// FTP serves this Fs directly.
func TestFTPView(t *testing.T) {
	e := setup(t)
	fsys := e.s.Fs(e.alice, e.root)
	list := func(dir string) string {
		f, err := fsys.Open(dir)
		if err != nil {
			return "ERR"
		}
		defer f.Close()
		infos, _ := f.Readdir(-1)
		return names(infos)
	}
	if got := list("/"); got != "Mixed,Open" {
		t.Errorf("alice root shows %q, want Mixed,Open (no Secret)", got)
	}
	if got := list("/Mixed"); got != "Y.mp4" {
		t.Errorf("Mixed shows %q, want only the granted file", got)
	}
	if got := list("/Open"); got != "A.mp4" {
		t.Errorf("Open shows %q", got)
	}
	if got := list("/Secret"); got != "ERR" {
		t.Errorf("ungranted folder opened: %q", got)
	}
	if _, err := fsys.Stat("/Secret/B.mp4"); err == nil {
		t.Error("stat of ungranted file works")
	}
	if _, err := fsys.Open("/Mixed/Z.mp4"); err == nil {
		t.Error("ungranted sibling opens")
	}
	f, err := fsys.Open("/Open/A.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(f); string(b) != "aaa" {
		t.Errorf("read %q", b)
	}
	f.Close()
	if _, err := fsys.Create("/Open/new.txt"); err == nil {
		t.Error("FTP can write")
	}
	if err := fsys.Remove("/Open/A.mp4"); err == nil {
		t.Error("FTP can delete")
	}
	rootOf := func(u *auth.User) string {
		f, _ := e.s.Fs(u, e.root).Open("/")
		defer f.Close()
		i, _ := f.Readdir(-1)
		return names(i)
	}
	if got := rootOf(e.admin); got != "Mixed,Open,Secret" {
		t.Errorf("admin root shows %q", got)
	}
	if got := rootOf(e.g); got != "" {
		t.Errorf("grantless guest root shows %q", got)
	}
}

func TestWebDAVView(t *testing.T) {
	e := setup(t)
	h := func(u *auth.User) http.Handler { return davFor(e, u) }
	do := func(u *auth.User, method, p string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		var body io.Reader
		if method == "PUT" {
			body = strings.NewReader("x")
		}
		r := httptest.NewRequest(method, p, body)
		r.Header.Set("Depth", "1")
		h(u).ServeHTTP(rr, r)
		return rr
	}
	if rr := do(e.alice, "GET", "/dav/movies/Open/A.mp4"); rr.Code != 200 || rr.Body.String() != "aaa" {
		t.Errorf("allowed GET: %d %q", rr.Code, rr.Body)
	}
	if rr := do(e.alice, "GET", "/dav/movies/Secret/B.mp4"); rr.Code != 404 {
		t.Errorf("denied GET: %d", rr.Code)
	}
	if rr := do(e.alice, "GET", "/dav/movies/Mixed/Z.mp4"); rr.Code != 404 {
		t.Errorf("denied sibling GET: %d", rr.Code)
	}
	if rr := do(e.g, "GET", "/dav/movies/Open/A.mp4"); rr.Code != 404 {
		t.Errorf("guest without grant GET: %d", rr.Code)
	}
	if rr := do(e.alice, "PROPFIND", "/dav/movies/"); rr.Code != 207 || strings.Contains(rr.Body.String(), "Secret") || !strings.Contains(rr.Body.String(), "Open") {
		t.Errorf("PROPFIND must list only granted folders: %d %s", rr.Code, rr.Body)
	}
	for _, m := range []string{"PUT", "DELETE", "MKCOL"} {
		if rr := do(e.admin, m, "/dav/movies/Open/new"); rr.Code < 400 {
			t.Errorf("%s allowed on read-only library: %d", m, rr.Code)
		}
	}
	if _, err := os.Stat(filepath.Join(e.root, "Open", "A.mp4")); err != nil {
		t.Error("file vanished")
	}
}

func TestGrantsAPIAdminOnly(t *testing.T) {
	e := setup(t)
	mux := http.NewServeMux()
	e.s.Routes(mux, func(h http.Handler) http.Handler { // stand-in for auth.Require: user comes from a header
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := map[string]*auth.User{"admin": e.admin, "alice": e.alice}[r.Header.Get("X-As")]
			h.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
		})
	})
	do := func(as, method, url, body string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Header.Set("X-As", as)
		mux.ServeHTTP(rr, r)
		return rr
	}
	if rr := do("alice", "PUT", "/api/users/2/grants", `{"grants":[{"path":""}]}`); rr.Code != 403 {
		t.Errorf("non-admin set grants: %d", rr.Code)
	}
	if rr := do("alice", "GET", "/api/access/tree", ""); rr.Code != 403 {
		t.Errorf("non-admin read tree: %d", rr.Code)
	}
	if rr := do("admin", "PUT", "/api/users/"+itoa(e.alice.ID)+"/grants", `{"grants":[{"path":"Secret","write":true}]}`); rr.Code != 204 {
		t.Errorf("admin set grants: %d", rr.Code)
	}
	if !e.s.For(e.alice).Can("Secret/B.mp4", true) || e.s.For(e.alice).Can("Open/A.mp4", false) {
		t.Error("grants not replaced")
	}
	if rr := do("admin", "GET", "/api/access/tree", ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"Secret/B.mp4"`) {
		t.Errorf("tree: %d %s", rr.Code, rr.Body)
	}
}

func itoa(i int64) string { return strconv.FormatInt(i, 10) }

func davFor(e *env, u *auth.User) http.Handler {
	return &webdav.Handler{Prefix: "/dav/movies", FileSystem: e.s.Dav(u, e.root), LockSystem: webdav.NewMemLS()}
}
