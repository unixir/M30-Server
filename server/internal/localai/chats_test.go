package localai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"m30cloud/internal/auth"
)

func TestChats(t *testing.T) {
	user := int64(1)
	req := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{ID: user, Name: "u", Admin: true})))
		})
	}
	mux := http.NewServeMux()
	(&Service{Upstream: "http://127.0.0.1:1", Chats: &Chats{Dir: t.TempDir()}}).Routes(mux, req)
	do := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	chat := `{"id":"abc-1","title":"Hello","msgs":[{"role":"user","content":"hi"}]}`
	if c, _ := do("PUT", "/api/localai/chats/abc-1", chat); c != 200 {
		t.Fatalf("put: %d", c)
	}
	do("PUT", "/api/localai/chats/abc-2", `{"id":"abc-2","title":"Second","msgs":[]}`)
	if c, b := do("GET", "/api/localai/chats/abc-1", ""); c != 200 || b != chat {
		t.Fatalf("get: %d %s", c, b)
	}
	var list []ChatMeta
	_, b := do("GET", "/api/localai/chats", "")
	json.Unmarshal([]byte(b), &list)
	if len(list) != 2 || list[0].Title == "" || list[0].At.IsZero() {
		t.Fatalf("list %s", b)
	}
	for _, bad := range []struct{ path, body string }{
		{"/api/localai/chats/..%2F..%2Fx", chat},       // escaping the folder
		{"/api/localai/chats/other", chat},             // id in the body differs from the path
		{"/api/localai/chats/abc-3", `not json`},       // not a chat
		{"/api/localai/chats/abc-3", `{"id":"abc-3"}`}, // no messages
	} {
		if c, _ := do("PUT", bad.path, bad.body); c != 400 && c != 404 {
			t.Fatalf("PUT %s %q: %d", bad.path, bad.body, c)
		}
	}
	user = 2 // another admin sees none of these
	if _, b := do("GET", "/api/localai/chats", ""); strings.TrimSpace(b) != "[]" {
		t.Fatalf("other user's list: %s", b)
	}
	if c, _ := do("GET", "/api/localai/chats/abc-1", ""); c != 404 {
		t.Fatalf("other user's get: %d", c)
	}
	user = 1
	if c, _ := do("DELETE", "/api/localai/chats/abc-1", ""); c != 204 {
		t.Fatalf("delete: %d", c)
	}
	if c, _ := do("GET", "/api/localai/chats/abc-1", ""); c != 404 {
		t.Fatalf("after delete: %d", c)
	}
}

func TestChatAnswersLoggedOnce(t *testing.T) {
	dir := t.TempDir()
	c := &Chats{Dir: dir, Work: filepath.Join(dir, "work-chat.json")}
	c.logAnswer(json.RawMessage(`[{"role":"user","content":"hi"},{"role":"assistant","content":"","by":"pc"}]`))   // still streaming
	c.logAnswer(json.RawMessage(`[{"role":"user","content":"hi"},{"role":"assistant","content":"mini","by":"mini"}]`)) // Mini: not US-1
	full := json.RawMessage(`[{"role":"user","content":"What is DI?"},{"role":"assistant","content":"Dependency injection is...","by":"pc"}]`)
	c.logAnswer(full)
	c.logAnswer(full) // saved again
	var got []Sample
	b, _ := os.ReadFile(c.Work)
	_ = json.Unmarshal(b, &got)
	if len(got) != 1 || got[0].Prompt != "Owner: What is DI?" || got[0].Answer != "Dependency injection is..." {
		t.Fatalf("logged %s", b)
	}
}
