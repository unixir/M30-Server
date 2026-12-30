package localai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"m30cloud/internal/httpx"
)

func TestKeepAlive(t *testing.T) {
	const every = 20 * time.Millisecond
	mux := http.NewServeMux()
	mux.HandleFunc("/slow", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(5 * every) // waits in line
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		_, _ = io.WriteString(w, "data: {\"a\":")
		time.Sleep(5 * every) // stops inside a line: nothing may come in between
		_, _ = io.WriteString(w, "1}\n\n")
		time.Sleep(5 * every)
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	})
	mux.HandleFunc("/late-error", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(5 * every)
		httpx.Error(w, 502, "the PC is off")
	})
	mux.HandleFunc("/error", func(w http.ResponseWriter, _ *http.Request) { httpx.Error(w, 502, "the PC is off") })
	srv := httptest.NewServer(keepAlive(mux, every))
	defer srv.Close()
	get := func(path, accept string) (int, string) {
		r, _ := http.NewRequest("GET", srv.URL+path, nil)
		r.Header.Set("Accept", accept)
		res, err := srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(b)
	}
	code, b := get("/slow", "text/event-stream")
	if code != 200 || !strings.HasPrefix(b, ":\n\n") || !strings.Contains(b, `data: {"a":1}`+"\n\n:\n\n") || !strings.HasSuffix(b, "data: [DONE]\n\n") {
		t.Fatalf("%d %q", code, b)
	}
	if _, b := get("/slow", "*/*"); strings.Contains(b, ":\n\n:") || strings.HasPrefix(b, ":") {
		t.Fatalf("not asked for: %q", b)
	}
	if code, b := get("/late-error", "text/event-stream"); code != 200 || !strings.Contains(b, `data: {"error":"the PC is off"}`) {
		t.Fatalf("%d %q", code, b)
	}
	if code, b := get("/error", "text/event-stream"); code != 502 || strings.Contains(b, "data:") {
		t.Fatalf("an error in time keeps its status: %d %q", code, b)
	}
}
