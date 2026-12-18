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
	"regexp"
	"strings"
	"testing"
	"time"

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
	call := caller(s)
	if w := call("POST", "/api/code", map[string]string{"name": "Hello", "template": "console"}); w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := call("POST", "/api/code", map[string]string{"name": "Hello", "template": "console"}); w.Code != http.StatusConflict {
		t.Errorf("create twice: %d", w.Code)
	}
	if w := call("PUT", "/api/code/Hello/file", map[string]string{"path": "Program.cs", "text": "var name = Console.ReadLine();\nConsole.WriteLine($\"hi {name}\");"}); w.Code != 204 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	st, err := s.Run(context.Background(), "Hello", filepath.Join(s.Dir, "Hello"), "run", "", "Ann\n")
	if err != nil || st.Exit != 0 || strings.TrimSpace(st.Output) != "hi Ann" {
		t.Errorf("run: %+v, %v", st, err)
	}
	call("PUT", "/api/code/Hello/file", map[string]string{"path": "Program.cs", "text": "int x = \"no\";"})
	if st, _ = s.Run(context.Background(), "Hello", filepath.Join(s.Dir, "Hello"), "build", "", ""); st.Exit == 0 || !strings.Contains(st.Output, "Program.cs(1,9): error CS0029") || strings.Contains(st.Output, "proj]") {
		t.Errorf("broken build: %+v", st)
	}
	if w := call("GET", "/api/code/Hello/files", nil); !strings.Contains(w.Body.String(), "Hello.csproj") {
		t.Errorf("files: %s", w.Body)
	}
	if w := call("GET", "/api/code/Nope/files", nil); w.Code != 404 {
		t.Errorf("missing project: %d", w.Code)
	}
}

// caller serves s's routes to an admin.
func caller(s *Service) func(method, url string, body any) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	s.Routes(mux, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{Name: "t", Admin: true})))
		})
	})
	return func(method, url string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, url, bytes.NewReader(b)))
		return w
	}
}

func TestFolders(t *testing.T) {
	s := &Service{Dir: t.TempDir(), Work: t.TempDir()}
	os.MkdirAll(filepath.Join(s.Dir, "Shop.API"), 0o755) // dots and dashes are fine in a name
	call := caller(s)
	ok := func(w *httptest.ResponseRecorder, what string) {
		t.Helper()
		if w.Code >= 300 {
			t.Fatalf("%s: %d %s", what, w.Code, w.Body)
		}
	}
	ok(call("PUT", "/api/code/Shop.API/folder", map[string]string{"path": "Models/Dto"}), "mkdir")
	ok(call("PUT", "/api/code/Shop.API/file", map[string]string{"path": "Models/Order.cs", "text": "class Order {}"}), "put")
	ok(call("POST", "/api/code/Shop.API/move", map[string]string{"from": "Models", "to": "Domain"}), "move folder")
	if w := call("POST", "/api/code/Shop.API/move", map[string]string{"from": "Domain", "to": "Domain/Inner"}); w.Code != http.StatusConflict {
		t.Errorf("move into itself: %d", w.Code)
	}
	if w := call("PUT", "/api/code/Shop.API/folder", map[string]string{"path": "Domain/obj"}); w.Code != 400 {
		t.Errorf("obj folder: %d", w.Code)
	}
	w := call("GET", "/api/code/Shop.API/files", nil)
	if b := w.Body.String(); !strings.Contains(b, `"files":["Domain/Order.cs"]`) || !strings.Contains(b, `"dirs":["Domain","Domain/Dto"]`) {
		t.Errorf("files: %s", b)
	}
	os.WriteFile(filepath.Join(s.Dir, "Shop.API", "logo.png"), []byte{0x89, 'P', 'N', 'G', 0, 1}, 0o644)
	if w := call("GET", "/api/code/Shop.API/file?path=logo.png", nil); !strings.Contains(w.Body.String(), `"binary":true`) {
		t.Errorf("binary: %s", w.Body)
	}
	ok(call("DELETE", "/api/code/Shop.API/folder?path=Domain", nil), "rmdir")
	if _, err := os.Stat(filepath.Join(s.Dir, "Shop.API", "Domain")); err == nil {
		t.Error("folder still there")
	}
}

func TestTarget(t *testing.T) {
	src := t.TempDir()
	put := func(p, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(src, p)), 0o755)
		os.WriteFile(filepath.Join(src, p), []byte(text), 0o644)
	}
	put("Api/Api.csproj", `<Project Sdk="Microsoft.NET.Sdk.Web"></Project>`)
	put("Core/Core.csproj", `<Project Sdk="Microsoft.NET.Sdk"></Project>`)
	put("Api/bin/Old.csproj", "build output: ignored")
	if got, err := target(src, "build", ""); err == nil {
		t.Errorf("two projects, no solution: picked %q", got)
	}
	if got, _ := target(src, "run", ""); got != "Api/Api.csproj" {
		t.Errorf("run picked %q", got)
	}
	put("Shop.slnx", "<Solution />")
	if got, _ := target(src, "build", ""); got != "Shop.slnx" {
		t.Errorf("build picked %q", got)
	}
	if got, _ := target(src, "build", "Core/Core.csproj"); got != "Core/Core.csproj" {
		t.Errorf("asked for Core, got %q", got)
	}
	if _, err := target(src, "build", "../x.csproj"); err == nil {
		t.Error("a project outside should be refused")
	}
}

func TestPythonRules(t *testing.T) {
	if !isPython([]string{"main.py", "util/x.py"}) || isPython([]string{"a.py", "App.csproj"}) || isPython([]string{"README.md"}) {
		t.Error("isPython")
	}
	for _, c := range []struct {
		files      []string
		want, pick string
		bad        bool
	}{
		{[]string{"app.py", "main.py"}, "", "main.py", false},
		{[]string{"bot.py", "test_bot.py", "lib/util.py"}, "", "bot.py", false},
		{[]string{"a.py", "b.py"}, "", "", true},
		{[]string{"test_a.py"}, "", "", true},
		{[]string{"a.py", "b.py"}, "b.py", "b.py", false},
		{[]string{"main.py"}, "../etc/x.py", "main.py", false},
	} {
		got, err := pyEntry(c.files, c.want)
		if got != c.pick || (err != nil) != c.bad {
			t.Errorf("pyEntry(%v, %q) = %q, %v", c.files, c.want, got, err)
		}
	}
	if hasPackages([]byte("# none\n\n  # still none\n")) || !hasPackages([]byte("# x\nrequests==2.32.3\n")) {
		t.Error("hasPackages")
	}
}

// A real round trip on a machine with the sandbox user and python3 (the phone): create, run with input, test, a
// syntax error found by Build, and a traceback whose paths are relative to the project.
func TestPythonProject(t *testing.T) {
	if _, err := sandbox.Python(); err != nil {
		t.Skip(err)
	}
	if err := sandbox.Own(t.TempDir()); err != nil {
		t.Skip(err) // Windows, or Linux without the sandbox user, e.g. GitHub's runner
	}
	s := &Service{Dir: t.TempDir(), Work: t.TempDir()}
	if d := os.Getenv("M30_TOOLS_DIR"); d != "" {
		s.Work = filepath.Join(d, "test")
		t.Cleanup(func() { os.RemoveAll(s.Work) })
	}
	call := caller(s)
	if w := call("POST", "/api/code", map[string]string{"name": "Py", "template": "python"}); w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	src := filepath.Join(s.Dir, "Py")
	run := func(action, input string) Step {
		t.Helper()
		st, err := s.Run(context.Background(), "Py", src, action, "", input)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	if st := run("run", "Ann\n"); st.Exit != 0 || strings.TrimSpace(st.Output) != "Hello, Ann!" {
		t.Errorf("run: %+v", st)
	}
	if st := run("run", ""); strings.TrimSpace(st.Output) != "Hello, world!" {
		t.Errorf("run without input: %+v", st)
	}
	if st := run("test", ""); st.Exit != 0 || !strings.Contains(st.Output, "OK") {
		t.Errorf("test: %+v", st)
	}
	call("PUT", "/api/code/Py/file", map[string]string{"path": "main.py", "text": "def f(:\n    pass\n"})
	if st := run("build", ""); st.Exit == 0 || !strings.Contains(st.Output, "main.py(1,7): error") {
		t.Errorf("build: %+v", st)
	}
	call("PUT", "/api/code/Py/file", map[string]string{"path": "main.py", "text": "1 / 0\n"})
	if st := run("run", ""); st.Exit == 0 || !strings.Contains(st.Output, `File "main.py", line 1`) {
		t.Errorf("traceback: %+v", st)
	}
}

// Start keeps a web server running, /send reaches it (localhost only), /app shows its log, /stop ends it.
func TestPythonApp(t *testing.T) {
	if _, err := sandbox.Python(); err != nil {
		t.Skip(err)
	}
	if err := sandbox.Own(t.TempDir()); err != nil {
		t.Skip(err)
	}
	s := &Service{Dir: t.TempDir(), Work: t.TempDir()}
	if d := os.Getenv("M30_TOOLS_DIR"); d != "" {
		s.Work = filepath.Join(d, "test")
		t.Cleanup(func() { os.RemoveAll(s.Work) })
	}
	t.Cleanup(func() { s.stopApp("") })
	call := caller(s)
	call("POST", "/api/code", map[string]string{"name": "Api", "template": "python"})
	call("PUT", "/api/code/Api/file", map[string]string{"path": "main.py", "text": `import http.server, json
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        out = json.dumps({"path": self.path, "got": json.loads(body), "kind": self.headers["X-Kind"]}).encode()
        self.send_response(201); self.send_header("Content-Type", "application/json"); self.end_headers(); self.wfile.write(out)
print("listening", flush=True)
http.server.HTTPServer(("127.0.0.1", 8000), H).serve_forever()
`})
	if w := call("POST", "/api/code/Api/start", map[string]string{}); w.Code != 200 || !strings.Contains(w.Body.String(), `"step":"start"`) {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	req := map[string]any{"method": "POST", "url": "http://localhost:8000/todos", "body": `{"a": 1}`, "headers": [][2]string{{"X-Kind", "test"}, {"Content-Type", "application/json"}}}
	var w *httptest.ResponseRecorder
	for i := 0; i < 50; i++ {
		if w = call("POST", "/api/code/Api/send", req); w.Code == 200 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if b := w.Body.String(); w.Code != 200 || !strings.Contains(b, `"status":201`) || !strings.Contains(b, `\"got\": {\"a\": 1}`) || !strings.Contains(b, `\"kind\": \"test\"`) {
		t.Errorf("send: %d %s", w.Code, b)
	}
	if w := call("POST", "/api/code/Api/send", map[string]any{"method": "GET", "url": "http://example.com/"}); w.Code != 400 {
		t.Errorf("outside URL: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/api/code/Api/app", nil); !strings.Contains(w.Body.String(), `"running":true`) || !strings.Contains(w.Body.String(), "listening") {
		t.Errorf("app: %s", w.Body)
	}
	call("POST", "/api/code/Api/stop", nil)
	if w := call("GET", "/api/code/Api/app", nil); strings.Contains(w.Body.String(), `"running":true`) {
		t.Errorf("after stop: %s", w.Body)
	}
}

// The .NET Web API template, started, answers the request in its own .http file (where a .NET SDK is installed).
func TestWebAPI(t *testing.T) {
	if out, err := exec.Command("dotnet", "--list-sdks").Output(); err != nil || len(bytes.TrimSpace(out)) == 0 {
		t.Skip("no .NET SDK here")
	}
	if err := sandbox.Own(t.TempDir()); err != nil {
		t.Skip(err)
	}
	s := &Service{Dir: t.TempDir(), Work: t.TempDir()}
	if d := os.Getenv("M30_TOOLS_DIR"); d != "" {
		s.Work = filepath.Join(d, "test")
		t.Cleanup(func() { os.RemoveAll(s.Work) })
	}
	t.Cleanup(func() { s.stopApp("") })
	call := caller(s)
	if w := call("POST", "/api/code", map[string]string{"name": "Shop", "template": "webapi"}); w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	httpFile, _ := os.ReadFile(filepath.Join(s.Dir, "Shop", "Shop.http"))
	m := regexp.MustCompile(`@\w+\s*=\s*(http://\S+)`).FindSubmatch(httpFile)
	if m == nil {
		t.Fatalf("Shop.http: %s", httpFile)
	}
	if w := call("POST", "/api/code/Shop/start", map[string]string{}); w.Code != 200 || !strings.Contains(w.Body.String(), `"step":"start"`) {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	var w *httptest.ResponseRecorder
	for i := 0; i < 120; i++ {
		if w = call("POST", "/api/code/Shop/send", map[string]any{"method": "GET", "url": string(m[1]) + "/weatherforecast/"}); w.Code == 200 {
			break
		}
		time.Sleep(time.Second)
	}
	if !strings.Contains(w.Body.String(), `"status":200`) || !strings.Contains(w.Body.String(), "temperatureC") {
		log := call("GET", "/api/code/Shop/app", nil)
		t.Errorf("send: %d %s\napp: %s", w.Code, w.Body, log.Body)
	}
}

// The FastAPI template installs its packages, passes its tests and answers api.http once started. It downloads from
// PyPI, so it runs only with M30_NET_TESTS=1.
func TestPyAPI(t *testing.T) {
	if os.Getenv("M30_NET_TESTS") == "" {
		t.Skip("set M30_NET_TESTS=1: it installs packages from PyPI")
	}
	if err := sandbox.Own(t.TempDir()); err != nil {
		t.Skip(err)
	}
	s := &Service{Dir: t.TempDir(), Work: t.TempDir()}
	if d := os.Getenv("M30_TOOLS_DIR"); d != "" {
		s.Work = filepath.Join(d, "test")
		t.Cleanup(func() { os.RemoveAll(s.Work) })
	}
	t.Cleanup(func() { s.stopApp("") })
	call := caller(s)
	call("POST", "/api/code", map[string]string{"name": "Todo", "template": "pyapi"})
	if st, err := s.Run(context.Background(), "Todo", filepath.Join(s.Dir, "Todo"), "test", "", ""); err != nil || st.Exit != 0 {
		t.Fatalf("test: %+v %v", st, err)
	}
	if w := call("POST", "/api/code/Todo/start", map[string]string{}); !strings.Contains(w.Body.String(), `"step":"start"`) {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	add := map[string]any{"method": "POST", "url": "http://localhost:8000/todos", "body": `{"title": "x"}`, "headers": [][2]string{{"Content-Type", "application/json"}}}
	var w *httptest.ResponseRecorder
	for i := 0; i < 60; i++ {
		if w = call("POST", "/api/code/Todo/send", add); w.Code == 200 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if !strings.Contains(w.Body.String(), `"status":201`) {
		t.Errorf("send: %d %s\napp: %s", w.Code, w.Body, call("GET", "/api/code/Todo/app", nil).Body)
	}
}

// A local model's tool calls reach the project: a fake llama-server asks for write_file, then list_files, then
// answers in text, which ends the turn.
func TestAgentLoop(t *testing.T) {
	round := 0
	var sawTool bool
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []map[string]any
			Tools    []any
		}
		json.NewDecoder(r.Body).Decode(&req)
		if len(req.Tools) != len(tools) || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("tools %d, auth %q", len(req.Tools), r.Header.Get("Authorization"))
		}
		last := req.Messages[len(req.Messages)-1]
		sawTool = sawTool || (last["role"] == "tool" && last["content"] == "written")
		round++
		msg := map[string]any{"role": "assistant", "content": "Done: added notes.txt."}
		switch round {
		case 1:
			msg = map[string]any{"role": "assistant", "content": "", "tool_calls": []any{map[string]any{"id": "1", "type": "function",
				"function": map[string]any{"name": "write_file", "arguments": `{"path": "notes.txt", "content": "hi"}`}}}}
		case 2:
			msg = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": "2", "type": "function",
				"function": map[string]any{"name": "list_files", "arguments": "{}"}}}}
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": msg}}, "usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 2}})
	}))
	defer llm.Close()
	s := &Service{Dir: t.TempDir(), Work: t.TempDir(), Models: []Model{{ID: "fake", Label: "Fake", URL: llm.URL, Key: "k", Context: 8192}}}
	os.MkdirAll(filepath.Join(s.Dir, "P"), 0o755)
	call := caller(s)
	if w := call("POST", "/api/code/P/agent", map[string]string{"model": "fake", "prompt": "add notes"}); w.Code != http.StatusAccepted {
		t.Fatalf("ask: %d %s", w.Code, w.Body)
	}
	var st struct {
		Running bool
		Steps   []agentStep
	}
	for i := 0; i < 100; i++ {
		json.Unmarshal(call("GET", "/api/code/P/agent", nil).Body.Bytes(), &st)
		if !st.Running {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if b, _ := os.ReadFile(filepath.Join(s.Dir, "P", "notes.txt")); string(b) != "hi" || !sawTool || round != 3 {
		t.Errorf("file %q, saw tool result %v, rounds %d", b, sawTool, round)
	}
	kinds := []string{}
	for _, s := range st.Steps {
		kinds = append(kinds, s.Kind+":"+s.Tool+s.Text)
	}
	if got := strings.Join(kinds, " | "); got != "you:add notes | tool:write_file notes.txt | tool:list_files | text:Done: added notes.txt." {
		t.Errorf("steps: %s", got)
	}
}

// Claude Code reaches the tools over MCP with the run's token, and only with it.
func TestMCP(t *testing.T) {
	s := &Service{Dir: t.TempDir(), Work: t.TempDir()}
	os.MkdirAll(filepath.Join(s.Dir, "P"), 0o755)
	mux := http.NewServeMux()
	s.Routes(mux, func(h http.Handler) http.Handler { return h })
	s.agents = map[string]*agentRun{"P": {name: "P", token: "abc", running: true}}
	rpc := func(token, body string) (int, string) {
		r := httptest.NewRequest("POST", "/api/code-mcp/"+token, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:5555"
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if c, b := rpc("abc", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`); c != 200 || !strings.Contains(b, `"protocolVersion":"2025-06-18"`) {
		t.Errorf("initialize: %d %s", c, b)
	}
	if c, _ := rpc("abc", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); c != 202 {
		t.Errorf("notification: %d", c)
	}
	if _, b := rpc("abc", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`); !strings.Contains(b, `"name":"edit_file"`) || !strings.Contains(b, `"inputSchema"`) {
		t.Errorf("tools/list: %s", b)
	}
	if _, b := rpc("abc", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"write_file","arguments":{"path":"a.py","content":"print(1)"}}}`); !strings.Contains(b, `"isError":false`) {
		t.Errorf("tools/call: %s", b)
	}
	if _, b := rpc("abc", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"edit_file","arguments":{"path":"a.py","old_text":"nope","new_text":"x"}}}`); !strings.Contains(b, `"isError":true`) {
		t.Errorf("failed edit: %s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(s.Dir, "P", "a.py")); string(b) != "print(1)" {
		t.Errorf("a.py = %q", b)
	}
	if c, _ := rpc("wrong", `{"jsonrpc":"2.0","id":5,"method":"tools/list"}`); c != 404 {
		t.Errorf("wrong token: %d", c)
	}
}

// A real agent on a small Python task, on the phone: M30_AGENT=claude:haiku uses the Claude Code CLI with its token
// in CLAUDE_CODE_OAUTH_TOKEN; M30_AGENT=<llama-server URL> (key in M30_AGENT_KEY) a local model.
func TestRealAgent(t *testing.T) {
	which := os.Getenv("M30_AGENT")
	if which == "" {
		t.Skip("set M30_AGENT: it uses a real model")
	}
	if err := sandbox.Own(t.TempDir()); err != nil {
		t.Skip(err)
	}
	s := &Service{Dir: t.TempDir(), Work: t.TempDir()}
	if d := os.Getenv("M30_TOOLS_DIR"); d != "" {
		s.Work = filepath.Join(d, "test")
		t.Cleanup(func() { os.RemoveAll(s.Work) })
	}
	model := "local"
	if m, ok := strings.CutPrefix(which, "claude:"); ok {
		model = m
		s.Claude = func() (string, string, error) { return "claude", os.Getenv("CLAUDE_CODE_OAUTH_TOKEN"), nil }
	} else {
		s.Models = []Model{{ID: "local", Label: "Local", URL: which, Key: os.Getenv("M30_AGENT_KEY"), NoThink: true, Context: 8192}}
	}
	mux := http.NewServeMux()
	s.Routes(mux, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{Name: "t", Admin: true})))
		})
	})
	srv := httptest.NewServer(mux) // the CLI reaches the MCP route here
	defer srv.Close()
	s.Self = srv.URL
	call := caller(s)
	call("POST", "/api/code", map[string]string{"name": "Calc", "template": "python"})
	task := "Add a function add(a, b) to main.py that returns a + b, add a unittest test for it to test_main.py, and run the tests."
	if w := call("POST", "/api/code/Calc/agent", map[string]string{"model": model, "prompt": task}); w.Code != http.StatusAccepted {
		t.Fatalf("ask: %d %s", w.Code, w.Body)
	}
	var st agentStateForTest
	for start := time.Now(); time.Since(start) < 40*time.Minute; time.Sleep(2 * time.Second) {
		json.Unmarshal(call("GET", "/api/code/Calc/agent", nil).Body.Bytes(), &st)
		if !st.Running {
			break
		}
	}
	for _, x := range st.Steps {
		t.Logf("%s %s%s %s", x.Kind, x.Tool, clip(x.Text, 300), clip(strings.ReplaceAll(x.Output, "\n", " / "), 200))
	}
	t.Logf("tokens: %d read, %d written", st.In, st.Out)
	main, _ := os.ReadFile(filepath.Join(s.Dir, "Calc", "main.py"))
	if res, _ := s.Run(context.Background(), "Calc", filepath.Join(s.Dir, "Calc"), "test", "", ""); !strings.Contains(string(main), "def add") || res.Exit != 0 || strings.Count(res.Output, "... ok") < 2 {
		t.Errorf("main.py:\n%s\ntests: %+v", main, res)
	}
}

type agentStateForTest struct {
	Running bool
	Steps   []agentStep
	In, Out int
}
