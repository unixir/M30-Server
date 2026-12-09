package auth

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"m30cloud/internal/store"
)

func newServer(t *testing.T) (*Service, *http.ServeMux) {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := &Service{DB: db}
	mux := http.NewServeMux()
	s.Routes(mux)
	return s, mux
}

func call(mux *http.ServeMux, method, url, body string, hdr map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return rec
}

func TestSetupLoginCSRFAndRateLimit(t *testing.T) {
	s, mux := newServer(t)
	creds := `{"name":"admin","password":"correct horse battery"}`

	if c := call(mux, "POST", "/api/auth/setup", `{"name":"admin","password":"short"}`, nil).Code; c != 400 {
		t.Fatalf("short password accepted: %d", c)
	}
	rec := call(mux, "POST", "/api/auth/setup", creds, nil)
	if rec.Code != 200 {
		t.Fatalf("setup %d %s", rec.Code, rec.Body)
	}
	cookie := rec.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("session cookie must be HttpOnly + SameSite=Strict")
	}
	if c := call(mux, "POST", "/api/auth/setup", creds, nil).Code; c != 409 {
		t.Fatalf("second setup must be refused, got %d", c)
	}

	// Authenticated admin request works from same origin, is blocked cross-origin.
	if c := call(mux, "GET", "/api/users", "", nil, cookie).Code; c != 200 {
		t.Fatalf("list users %d", c)
	}
	newUser := `{"name":"mom","password":"another long pw"}`
	if c := call(mux, "POST", "/api/users", newUser, map[string]string{"Sec-Fetch-Site": "cross-site"}, cookie).Code; c != 403 {
		t.Fatalf("cross-site POST must be blocked, got %d", c)
	}
	if c := call(mux, "POST", "/api/users", newUser, map[string]string{"Origin": "http://evil.com"}, cookie).Code; c != 403 {
		t.Fatalf("foreign Origin must be blocked, got %d", c)
	}
	if c := call(mux, "POST", "/api/users", newUser, map[string]string{"Sec-Fetch-Site": "same-origin"}, cookie).Code; c != 201 {
		t.Fatalf("create user %d", c)
	}
	if call(mux, "GET", "/api/users", "", nil).Code != 401 {
		t.Fatal("no cookie must be 401")
	}

	// Non-admin cannot manage users.
	momCookie := call(mux, "POST", "/api/auth/login", newUser, nil).Result().Cookies()[0]
	if c := call(mux, "GET", "/api/users", "", nil, momCookie).Code; c != 403 {
		t.Fatalf("non-admin got %d", c)
	}

	// Basic auth (WebDAV) and rate limiting.
	if s.Basic("admin", "correct horse battery") == nil || s.Basic("admin", "nope") != nil {
		t.Fatal("basic auth wrong")
	}
	for range maxFails {
		call(mux, "POST", "/api/auth/login", `{"name":"admin","password":"wrong"}`, nil)
	}
	if c := call(mux, "POST", "/api/auth/login", creds, nil).Code; c != 429 {
		t.Fatalf("expected 429 after %d failures, got %d", maxFails, c)
	}
}

func TestGuestAccount(t *testing.T) {
	s, mux := newServer(t)
	cookie := call(mux, "POST", "/api/auth/setup", `{"name":"admin","password":"correct horse battery"}`, nil).Result().Cookies()[0]
	same := map[string]string{"Sec-Fetch-Site": "same-origin"}
	// "admin":true together with "guest":true must still give a plain guest.
	if c := call(mux, "POST", "/api/users", `{"name":"guesty","password":"guest password 1","guest":true,"admin":true}`, same, cookie).Code; c != 201 {
		t.Fatalf("create guest: %d", c)
	}
	u := s.verify("guesty", "guest password 1")
	if u == nil || !u.Guest || u.Admin {
		t.Fatalf("guest account wrong: %+v", u)
	}
	gc := call(mux, "POST", "/api/auth/login", `{"name":"guesty","password":"guest password 1"}`, nil).Result().Cookies()[0]
	if c := call(mux, "GET", "/api/users", "", nil, gc).Code; c != 403 {
		t.Fatalf("guest managed users: %d", c)
	}
	if !strings.Contains(call(mux, "GET", "/api/auth/state", "", nil, gc).Body.String(), `"guest":true`) {
		t.Fatal("state must tell the UI this is a guest")
	}
	// NoGuest: the wrapper used for Drive, Photos, torrents and system info.
	guarded := http.NewServeMux()
	guarded.Handle("GET /x", s.Require(NoGuest(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))))
	if c := call(guarded, "GET", "/x", "", nil, gc).Code; c != 403 {
		t.Fatalf("guest reached a guarded route: %d", c)
	}
	if c := call(guarded, "GET", "/x", "", nil, cookie).Code; c != 204 {
		t.Fatalf("admin blocked by NoGuest: %d", c)
	}
}
