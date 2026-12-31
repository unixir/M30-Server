package drive

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"m30cloud/internal/auth"
)

func TestSafeJoinBlocksEscape(t *testing.T) {
	root := t.TempDir()
	for _, bad := range []string{"../x", "../../etc/passwd", "a/../../x", `..\..\x`} {
		p, err := SafeJoin(root, bad)
		if err == nil && !strings.HasPrefix(p, root) {
			t.Fatalf("%q escaped to %q", bad, p)
		}
	}
	if p, _ := SafeJoin(root, "/a/b.txt"); p != filepath.Join(root, "a", "b.txt") {
		t.Fatalf("got %q", p)
	}
}

func TestChunkedUploadAndTrash(t *testing.T) {
	data := t.TempDir()
	MakeHome(data, "bob")
	h := &Handler{Data: data}
	mux := http.NewServeMux()
	withUser := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{ID: 1, Name: "bob"})))
		})
	}
	h.Routes(mux, withUser)

	do := func(method, url, body string) int {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, url, strings.NewReader(body)))
		return rec.Code
	}
	if c := do("PUT", "/api/files/upload?path=drive/a.txt&offset=0", "hello "); c != 204 {
		t.Fatalf("chunk1 %d", c)
	}
	if c := do("PUT", "/api/files/upload?path=drive/a.txt&offset=99", "x"); c != 409 {
		t.Fatalf("gap chunk should 409, got %d", c)
	}
	if c := do("PUT", "/api/files/upload?path=drive/a.txt&offset=6&final=1", "world"); c != 204 {
		t.Fatalf("chunk2 %d", c)
	}
	got, _ := os.ReadFile(filepath.Join(data, "users", "bob", "drive", "a.txt"))
	if string(got) != "hello world" {
		t.Fatalf("content %q", got)
	}
	// Cancelling throws the pieces away, leaves a finished file alone, and may be asked twice.
	do("PUT", "/api/files/upload?path=drive/b.txt&offset=0", "half")
	for _, p := range []string{"drive/b.txt", "drive/b.txt", "drive/a.txt"} {
		if c := do("DELETE", "/api/files/upload?path="+p, ""); c != 204 {
			t.Fatalf("cancel %s: %d", p, c)
		}
	}
	if parts, _ := os.ReadDir(filepath.Join(data, "users", "bob", ".uploads")); len(parts) != 0 {
		t.Fatalf("cancelled pieces are still there: %v", parts)
	}
	if got, err := os.ReadFile(filepath.Join(data, "users", "bob", "drive", "a.txt")); err != nil || string(got) != "hello world" {
		t.Fatalf("cancel touched a finished file: %q %v", got, err)
	}
	// Second upload with the same name must not overwrite.
	do("PUT", "/api/files/upload?path=drive/a.txt&offset=0&final=1", "v2")
	if _, err := os.Stat(filepath.Join(data, "users", "bob", "drive", "a (2).txt")); err != nil {
		t.Fatal("expected a (2).txt")
	}
	// "../alice/x" is clamped inside bob's home, never written into alice's.
	do("PUT", "/api/files/upload?path=../alice/x&offset=0&final=1", "x")
	if _, err := os.Stat(filepath.Join(data, "users", "alice", "x")); err == nil {
		t.Fatal("upload escaped the user's home")
	}
	if c := do("POST", "/api/files/delete", `{"paths":["drive"]}`); c != 400 {
		t.Fatalf("deleting top-level folder should 400, got %d", c)
	}
	if c := do("POST", "/api/files/delete", `{"paths":["drive/a.txt"]}`); c != 204 {
		t.Fatalf("delete %d", c)
	}
	trash, _ := os.ReadDir(filepath.Join(data, "users", "bob", ".trash"))
	if len(trash) != 1 {
		t.Fatalf("expected 1 item in trash, got %d", len(trash))
	}
}
