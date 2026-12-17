package code

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"m30cloud/internal/auth"
	"m30cloud/internal/sandbox"
)

func TestRelPath(t *testing.T) {
	for in, want := range map[string]string{"Program.cs": "Program.cs", "../../etc/passwd": "etc/passwd", `Models\Order.cs`: "Models/Order.cs", "/a/./b.cs": "a/b.cs"} {
		if got, err := relPath(in); err != nil || got != want {
			t.Errorf("relPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "/", "bin/x.dll", "obj/project.assets.json", "../obj/x"} {
		if _, err := relPath(bad); err == nil {
			t.Errorf("relPath(%q) should be refused", bad)
		}
	}
}

// The build folder follows the sources: edits copied, deletions and the program's own files removed, bin/ kept.
func TestSync(t *testing.T) {
	if err := sandbox.Own(t.TempDir()); err != nil {
		t.Skip(err) // Linux without the sandbox user, e.g. GitHub's runner
	}
	s := &Service{Dir: t.TempDir(), Work: t.TempDir()}
	src := filepath.Join(s.Dir, "P")
	write := func(p, text string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	write(filepath.Join(src, "Program.cs"), "v1")
	write(filepath.Join(src, "Models", "Old.cs"), "old")
	work, err := s.sync("P", src)
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(work, "bin", "P.dll"), "build output")
	write(filepath.Join(work, "output.txt"), "written by the program")
	write(filepath.Join(work, "Program.cs"), "wrecked by the program")
	os.Remove(filepath.Join(src, "Models", "Old.cs"))
	if _, err := s.sync("P", src); err != nil {
		t.Fatal(err)
	}
	files, _ := sources(work)
	if strings.Join(files, ",") != "Program.cs" {
		t.Errorf("work sources = %v", files)
	}
	if b, _ := os.ReadFile(filepath.Join(work, "Program.cs")); string(b) != "v1" {
		t.Errorf("Program.cs = %q", b)
	}
	if _, err := os.Stat(filepath.Join(work, "bin", "P.dll")); err != nil {
		t.Error("bin/ should stay between builds")
	}
}

// A real round trip where a .NET SDK is installed: create from a template, edit, build, run, test.
func TestProject(t *testing.T) {
	if out, err := exec.Command("dotnet", "--list-sdks").Output(); err != nil || len(bytes.TrimSpace(out)) == 0 {
		t.Skip("no .NET SDK here")
	}
	if err := sandbox.Own(t.TempDir()); err != nil {
		t.Skip(err) // Linux without the sandbox user, e.g. GitHub's runner
	}
	s := &Service{Dir: t.TempDir(), Work: t.TempDir()}
	if d := os.Getenv("M30_TOOLS_DIR"); d != "" { // on the phone: the sandbox user can't reach a test's temp folder
		s.Work = filepath.Join(d, "test")
		t.Cleanup(func() { os.RemoveAll(s.Work) })
	}
	mux := http.NewServeMux()
	s.Routes(mux, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{Name: "t", Admin: true})))
		})
	})
	call := func(method, url string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, url, bytes.NewReader(b)))
		return w
	}
	if w := call("POST", "/api/code", map[string]string{"name": "Hello", "template": "console"}); w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := call("POST", "/api/code", map[string]string{"name": "Hello", "template": "console"}); w.Code != http.StatusConflict {
		t.Errorf("create twice: %d", w.Code)
	}
	if w := call("PUT", "/api/code/Hello/file", map[string]string{"path": "Program.cs", "text": "var name = Console.ReadLine();\nConsole.WriteLine($\"hi {name}\");"}); w.Code != 204 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	st, err := s.Run(context.Background(), "Hello", filepath.Join(s.Dir, "Hello"), "run", "Ann\n")
	if err != nil || st.Exit != 0 || strings.TrimSpace(st.Output) != "hi Ann" {
		t.Errorf("run: %+v, %v", st, err)
	}
	call("PUT", "/api/code/Hello/file", map[string]string{"path": "Program.cs", "text": "int x = \"no\";"})
	if st, _ = s.Run(context.Background(), "Hello", filepath.Join(s.Dir, "Hello"), "build", ""); st.Exit == 0 || !strings.Contains(st.Output, "Program.cs(1,9): error CS0029") || strings.Contains(st.Output, "proj]") {
		t.Errorf("broken build: %+v", st)
	}
	if w := call("GET", "/api/code/Hello/files", nil); !strings.Contains(w.Body.String(), "Hello.csproj") {
		t.Errorf("files: %s", w.Body)
	}
	if w := call("GET", "/api/code/Nope/files", nil); w.Code != 404 {
		t.Errorf("missing project: %d", w.Code)
	}
}
