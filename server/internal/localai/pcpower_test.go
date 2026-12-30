package localai

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPCPower(t *testing.T) {
	now := time.UnixMilli(1_000_000)
	p := &PCPower{Key: []byte("k"), Now: func() time.Time { return now }}
	allow := true
	mux := http.NewServeMux()
	p.routes(mux, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !allow {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			h.ServeHTTP(w, r)
		})
	})
	want := func(method, path, body string, code int, has string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != code || !strings.Contains(w.Body.String(), has) {
			t.Fatalf("%s %s %s: %d %s, want %d %s", method, path, body, w.Code, w.Body, code, has)
		}
	}
	h := hmac.New(sha256.New, []byte("k"))
	h.Write([]byte("m30-pc-switch 1000000 us1"))
	mac := hex.EncodeToString(h.Sum(nil))
	const pc, poll = "/api/localai/pc", "/api/localai/pc/poll"
	want("GET", pc, "", 200, `"online":false`)
	want("PUT", pc, `{"want":"us1"}`, 409, "isn't connected")
	want("GET", poll+"?running=", "", 200, "")
	want("PUT", pc, `{"want":"calc.exe"}`, 400, "")
	want("PUT", pc, `{}`, 400, "")
	want("PUT", pc, `{"want":"code"}`, 400, "") // US-1 Code was removed on 30 Dec 2026
	allow = false
	want("PUT", pc, `{"want":"us1"}`, 403, "")
	allow = true
	want("PUT", pc, `{"want":"us1"}`, 200, `"pending":true`)
	want("GET", poll+"?running=", "", 200, "1000000 us1 "+mac+"\r\n")
	want("GET", poll+"?running=us1", "", 200, "1000000 us1 "+mac+"\r\n")
	want("GET", pc, "", 200, `{"online":true,"running":"us1","ready":false,"want":"us1","pending":false}`)
	want("GET", poll+"?running=us1&ready=1", "", 200, "")
	want("GET", pc, "", 200, `"ready":true`)
	want("PUT", pc, `{"want":""}`, 200, `"pending":true`)
	now = now.Add(2 * time.Minute) // the PC slept: the old switch is dropped
	want("GET", pc, "", 200, `"online":false,"running":""`)
	want("GET", poll+"?running=us1&ready=1", "", 200, "")
	want("GET", poll+"?running=x", "", 400, "")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", poll+"?running=", nil))
	if w.Body.Len() != 0 {
		t.Fatalf("an old switch was sent: %q", w.Body)
	}
}

func TestPCKey(t *testing.T) {
	f := filepath.Join(t.TempDir(), "k")
	a, err := PCKey(f)
	b, err2 := PCKey(f)
	if err != nil || err2 != nil || len(a) != 32 || string(a) != string(b) {
		t.Fatalf("%x %v, then %x %v", a, err, b, err2)
	}
	os.WriteFile(f, []byte("abcd"), 0o600)
	if _, err := PCKey(f); err == nil {
		t.Fatal("a short key was accepted")
	}
}
