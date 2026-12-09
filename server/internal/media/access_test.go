package media

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"m30cloud/internal/access"
	"m30cloud/internal/auth"
	"m30cloud/internal/store"
)

// newTestSvc builds a Service over a real SQLite db. User 1 is the admin.
func newTestSvc(t *testing.T, root string) (*Service, int64) {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := &Service{Root: root, Cache: t.TempDir(), Secret: []byte("k"), DB: db,
		Auth: &auth.Service{DB: db}, Acc: &access.Service{DB: db, Root: root},
		Dur: func(string) float64 { return 100 }}
	return s, addUser(t, s, "admin", true, false)
}

func addUser(t *testing.T, s *Service, name string, admin, guest bool) int64 {
	res, err := s.DB.Exec(`INSERT INTO users(name,hash,admin,guest,created) VALUES(?,?,?,?,0)`, name, "x", admin, guest)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

type fixture struct {
	s                 *Service
	admin, alice, bob int64 // alice: read Open/; bob: guest, no grants
	mux               *http.ServeMux
}

func setup(t *testing.T) *fixture {
	root := t.TempDir()
	for rel, body := range map[string]string{"Open/A.mp4": strings.Repeat("a", 1000), "Secret/B.mp4": strings.Repeat("b", 1000)} {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(body), 0o644)
	}
	s, admin := newTestSvc(t, root)
	f := &fixture{s: s, admin: admin, alice: addUser(t, s, "alice", false, false), bob: addUser(t, s, "bob", false, true)}
	if err := s.Acc.Set(f.alice, []access.Grant{{Path: "Open"}}); err != nil {
		t.Fatal(err)
	}
	f.mux = http.NewServeMux()
	f.mux.HandleFunc("GET /stream/{token}/{path...}", s.stream)
	f.mux.HandleFunc("GET /v/{code}", s.short)
	return f
}

// as calls an API handler as the given user (what Require does after the cookie check).
func (f *fixture) as(uid int64, h http.HandlerFunc, method, url, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	r = r.WithContext(auth.WithUser(r.Context(), f.s.Auth.UserByID(uid)))
	rr := httptest.NewRecorder()
	h(rr, r)
	return rr
}

func (f *fixture) get(url string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", url, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	rr := httptest.NewRecorder()
	f.mux.ServeHTTP(rr, r)
	return rr
}

func TestWebAPIListPosterDelete(t *testing.T) {
	f := setup(t)
	count := func(uid int64) string { return f.as(uid, f.s.list, "GET", "/api/movies", "").Body.String() }
	if b := count(f.alice); !strings.Contains(b, "Open/A.mp4") || strings.Contains(b, "Secret") {
		t.Fatalf("alice should see only Open: %s", b)
	}
	if b := count(f.bob); strings.Contains(b, "mp4") {
		t.Fatalf("guest without grants sees movies: %s", b)
	}
	if b := count(f.admin); !strings.Contains(b, "Open/A.mp4") || !strings.Contains(b, "Secret/B.mp4") {
		t.Fatalf("admin sees everything: %s", b)
	}
	if rr := f.as(f.alice, f.s.poster, "GET", "/api/movies/poster?path=Secret/B.mp4", ""); rr.Code != 404 {
		t.Fatalf("poster of ungranted movie: %d", rr.Code)
	}
	del := func(uid int64, p string) int {
		return f.as(uid, f.s.delete, "POST", "/api/movies/delete", `{"path":"`+p+`"}`).Code
	}
	if c := del(f.alice, "Open/A.mp4"); c != 403 {
		t.Fatalf("read-only grant deleted a movie: %d", c)
	}
	if c := del(f.alice, "Secret/B.mp4"); c != 403 {
		t.Fatalf("ungranted delete: %d", c)
	}
	_ = f.s.Acc.Set(f.alice, []access.Grant{{Path: "Open", Write: true}})
	if c := del(f.alice, "Open/A.mp4"); c != 204 {
		t.Fatalf("read-write grant could not delete: %d", c)
	}
}

func TestSignedStreamLinks(t *testing.T) {
	f := setup(t)
	exp := time.Now().Add(time.Hour).Unix()
	url := func(tok, rel string) string { return "/stream/" + tok + "/" + rel }

	if rr := f.get(url(f.s.signLink(f.alice, "Open/A.mp4", exp), "Open/A.mp4")); rr.Code != 200 || rr.Body.Len() != 1000 {
		t.Fatalf("allowed link: %d", rr.Code)
	}
	for name, u := range map[string]string{
		"valid signature but no grant": url(f.s.signLink(f.alice, "Secret/B.mp4", exp), "Secret/B.mp4"),
		"guest without grant":          url(f.s.signLink(f.bob, "Open/A.mp4", exp), "Open/A.mp4"),
		"expired":                      url(f.s.signLink(f.alice, "Open/A.mp4", time.Now().Add(-time.Minute).Unix()), "Open/A.mp4"),
		"token reused for other file":  url(f.s.signLink(f.alice, "Open/A.mp4", exp), "Secret/B.mp4"),
		"token of another user":        url(strconv.FormatInt(f.admin, 10)+f.s.signLink(f.alice, "Open/A.mp4", exp)[len(strconv.FormatInt(f.alice, 10)):], "Open/A.mp4"),
		"garbage":                      url("nope", "Open/A.mp4"),
	} {
		if rr := f.get(u); rr.Code != 404 {
			t.Errorf("%s: got %d, want 404", name, rr.Code)
		}
	}
	// Permissions are checked at play time: revoking the grant kills links already handed out.
	tok := f.s.signLink(f.alice, "Open/A.mp4", exp)
	_ = f.s.Acc.Set(f.alice, nil)
	if rr := f.get(url(tok, "Open/A.mp4")); rr.Code != 404 {
		t.Fatalf("revoked grant still streams: %d", rr.Code)
	}
	// Deleting the account also kills them.
	_ = f.s.Acc.Set(f.alice, []access.Grant{{Path: "Open"}})
	_, _ = f.s.DB.Exec(`DELETE FROM users WHERE id=?`, f.alice)
	if rr := f.get(url(tok, "Open/A.mp4")); rr.Code != 404 {
		t.Fatalf("deleted user still streams: %d", rr.Code)
	}
}

func TestShortLinks(t *testing.T) {
	f := setup(t)
	mk := func(uid int64, p string) *httptest.ResponseRecorder {
		return f.as(uid, f.s.link, "POST", "/api/movies/link", `{"path":"`+p+`"}`)
	}
	if rr := mk(f.alice, "Secret/B.mp4"); rr.Code != 404 {
		t.Fatalf("link for ungranted movie: %d", rr.Code)
	}
	if rr := mk(f.bob, "Open/A.mp4"); rr.Code != 404 {
		t.Fatalf("guest link without grant: %d", rr.Code)
	}
	rr := mk(f.alice, "Open/A.mp4")
	if rr.Code != 200 {
		t.Fatalf("link: %d %s", rr.Code, rr.Body)
	}
	var out struct{ Stream, Short string }
	_ = jsonUnmarshal(rr.Body.Bytes(), &out)
	if len(out.Short) != len("/v/")+8 {
		t.Fatalf("short %q", out.Short)
	}
	if r := f.get(out.Short); r.Code != 200 || r.Body.Len() != 1000 {
		t.Fatalf("short link: %d", r.Code)
	}
	if r := f.get(out.Stream); r.Code != 200 {
		t.Fatalf("long link: %d", r.Code)
	}
	if f.get("/v/aaaaaaaa").Code != 404 {
		t.Fatal("unknown code served")
	}
	_ = f.s.Acc.Set(f.alice, nil)
	if f.get(out.Short).Code != 404 {
		t.Fatal("short link outlived the grant")
	}
	_ = f.s.Acc.Set(f.alice, []access.Grant{{Path: "Open"}})
	_, _ = f.s.DB.Exec(`UPDATE links SET exp=1`)
	if f.get(out.Short).Code != 404 {
		t.Fatal("expired short link served")
	}
}

func TestResumePosition(t *testing.T) {
	f := setup(t)
	// Web player: explicit position, offered back in the list, forbidden outside the grant.
	if rr := f.as(f.alice, f.s.saveProgress, "POST", "/api/movies/progress", `{"path":"Open/A.mp4","pos":42,"dur":100}`); rr.Code != 204 {
		t.Fatalf("save: %d", rr.Code)
	}
	if rr := f.as(f.alice, f.s.saveProgress, "POST", "/api/movies/progress", `{"path":"Secret/B.mp4","pos":42,"dur":100}`); rr.Code != 403 {
		t.Fatalf("save outside grant: %d", rr.Code)
	}
	if b := f.as(f.alice, f.s.list, "GET", "/api/movies", "").Body.String(); !strings.Contains(b, `"resume":42`) {
		t.Fatalf("resume missing: %s", b)
	}
	if b := f.as(f.admin, f.s.list, "GET", "/api/movies", "").Body.String(); strings.Contains(b, `"resume":42`) {
		t.Fatalf("position leaked to another user: %s", b)
	}
	// Stream link: bytes served + Range offset -> position (file is 1000 bytes, "100 s" long).
	tok := f.s.signLink(f.alice, "Open/A.mp4", time.Now().Add(time.Hour).Unix())
	f.get("/stream/"+tok+"/Open/A.mp4", "Range", "bytes=200-599")
	if got := f.s.progressFor(f.alice)["Open/A.mp4"].Pos; got != 60 {
		t.Fatalf("estimated position = %v, want 60", got)
	}
	// The web player's own stream URL (noresume) must not overwrite its exact value.
	f.get("/stream/"+tok+"/Open/A.mp4?noresume=1", "Range", "bytes=0-299")
	if got := f.s.progressFor(f.alice)["Open/A.mp4"].Pos; got != 60 {
		t.Fatalf("noresume stream changed position to %v", got)
	}
	// Reading to the end = finished: forgotten.
	f.get("/stream/" + tok + "/Open/A.mp4")
	if _, ok := f.s.progressFor(f.alice)["Open/A.mp4"]; ok {
		t.Fatal("finished movie still offered for resume")
	}
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
