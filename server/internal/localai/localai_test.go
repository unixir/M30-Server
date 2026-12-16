package localai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"m30cloud/internal/auth"
)

func TestRelay(t *testing.T) {
	var gotPath, gotCookie string
	pc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotCookie = r.URL.Path, r.Header.Get("Cookie")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer pc.Close()
	var miniPath, miniAuth string
	mini := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		miniPath, miniAuth = r.URL.Path, r.Header.Get("Authorization")
	}))
	defer mini.Close()

	admin := true
	req := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{Name: "u", Admin: admin})))
		})
	}
	mux := http.NewServeMux()
	(&Service{Upstream: pc.URL, PC: "pc", Mini: mini.URL, MiniKey: "k1"}).Routes(mux, req)

	do := func(method, path string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		r.Header.Set("Cookie", "session=secret")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	if c := do("POST", "/api/localai/v1/chat/completions"); c != 200 || gotPath != "/v1/chat/completions" || gotCookie != "" {
		t.Fatalf("chat: code %d, path %q, cookie %q", c, gotPath, gotCookie)
	}
	if c := do("GET", "/api/localai/props"); c != 200 || gotPath != "/props" {
		t.Fatalf("props: code %d, path %q", c, gotPath)
	}
	if c := do("POST", "/api/localai/props"); c != 405 {
		t.Fatalf("changing the PC's settings must not be relayed, got %d", c)
	}
	gotPath = ""
	if c := do("GET", "/api/localai/mini/health"); c != 200 || miniPath != "/health" || miniAuth != "Bearer k1" || gotPath != "" {
		t.Fatalf("mini: code %d, mini path %q, pc path %q", c, miniPath, gotPath)
	}
	if c := do("POST", "/api/localai/slots"); c != 404 {
		t.Fatalf("unlisted endpoint must not be relayed, got %d", c)
	}
	admin = false
	if c := do("POST", "/api/localai/v1/chat/completions"); c != 403 {
		t.Fatalf("non-admin got %d", c)
	}
}

func TestAskAndUp(t *testing.T) {
	var got string
	pc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			b, _ := io.ReadAll(r.Body)
			got = string(b)
			w.Write([]byte(`{"choices":[{"message":{"content":"hi"}}],"usage":{"prompt_tokens":7,"completion_tokens":1}}`))
		}
	}))
	defer pc.Close()
	if !Up(context.Background(), pc.URL) || Up(context.Background(), "http://127.0.0.1:1") || Up(context.Background(), "") {
		t.Fatal("Up is wrong")
	}
	a, in, out, err := Ask(context.Background(), pc.URL, "sys", "q", []string{"data:image/png;base64,AA=="}, 0)
	if err != nil || a != "hi" || in != 7 || out != 1 {
		t.Fatalf("got %q %d %d %v", a, in, out, err)
	}
	if !strings.Contains(got, `"image_url"`) || !strings.Contains(got, `"role":"system"`) {
		t.Fatalf("request: %s", got)
	}
}
