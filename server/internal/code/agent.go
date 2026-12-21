package code

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/httpx"
	"m30cloud/internal/localai"
	"m30cloud/internal/usage"
)

// Agents work on one project on their own, like the agents in VS Code: they read and change files, build, test,
// run, start the app and send it requests until the task is done. Their tools are the Code page's own routes
// (s.self), so they can do what the page can and no more, in the same sandbox. Claude runs as the Claude Code CLI
// with all of its own tools off, offered these over MCP (s.mcp); the local models (llama-server) get them as
// OpenAI-style tools and run in agentLoop.

// Model is a local model an agent can use.
type Model struct {
	ID, Label string
	URL, Key  string      // its llama-server
	Off       func() bool // switched off in Settings (US-1 Mini); nil = never
	NoThink   bool        // ask it not to think first: too slow on the phone
	Context   int         // tokens it holds; tool output is cut to fit
}

var claudeModels = []struct{ ID, Label string }{{"opus", "Claude Opus"}, {"sonnet", "Claude Sonnet"}, {"haiku", "Claude Haiku"}}

const (
	maxRounds    = 60 // tool calls in one turn
	claudeLimit  = 30 * time.Minute
	localLimit   = 2 * time.Hour // US-1 Mini writes about 4 tokens a second
	claudeOutput = 30000         // characters of one tool's output a model sees
)

type agentStep struct {
	Kind   string `json:"kind"` // you, text, tool, error
	Text   string `json:"text,omitempty"`
	Tool   string `json:"tool,omitempty"`
	Output string `json:"output,omitempty"`
	Failed bool   `json:"failed,omitempty"`
}

type agentRun struct {
	mu      sync.Mutex
	name    string // the project
	model   string
	steps   []agentStep
	running bool
	cancel  context.CancelFunc
	token   string           // MCP access while Claude works
	msgs    []map[string]any // a local model's conversation, for follow-ups
	session string           // Claude's, for follow-ups
	in, out int
	project string // the project file or Python file the page runs
}

// AgentBusy says whether any project's agent is working.
func (s *Service) AgentBusy() bool {
	s.mu.Lock()
	list := make([]*agentRun, 0, len(s.agents))
	for _, a := range s.agents {
		list = append(list, a)
	}
	s.mu.Unlock()
	for _, a := range list {
		a.mu.Lock()
		r := a.running
		a.mu.Unlock()
		if r {
			return true
		}
	}
	return false
}

func (a *agentRun) add(st agentStep) {
	a.mu.Lock()
	a.steps = append(a.steps, st)
	a.mu.Unlock()
}

// ---- the tools ----

type toolDef struct {
	Name, Desc string
	Props      map[string]any
	Required   []string
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

var tools = []toolDef{
	{"list_files", "List the project's files and folders.", map[string]any{}, nil},
	{"read_file", "Read a text file of the project.", map[string]any{"path": str("Path in the project, e.g. Program.cs or src/app.py")}, []string{"path"}},
	{"write_file", "Create a file or replace all of its text. Folders are made as needed.", map[string]any{"path": str("Path in the project"), "content": str("The whole new text of the file")}, []string{"path", "content"}},
	{"edit_file", "Replace one exact piece of a file's text. old_text must occur exactly once: copy it from read_file, with enough lines around it.", map[string]any{"path": str("Path in the project"), "old_text": str("The text to replace, exactly as it is in the file"), "new_text": str("The text to put in its place")}, []string{"path", "old_text", "new_text"}},
	{"delete_file", "Delete a file.", map[string]any{"path": str("Path in the project")}, []string{"path"}},
	{"move_file", "Rename or move a file or folder.", map[string]any{"from": str("Its path now"), "to": str("The new path")}, []string{"from", "to"}},
	{"build", "Build the project (.NET) or check every Python file for syntax errors. Installs packages first when the project file or requirements.txt changed.", map[string]any{}, nil},
	{"test", "Run the tests (dotnet test, or Python's unittest / pytest).", map[string]any{}, nil},
	{"run", "Run the program once and return what it printed. It has no network and is stopped after 5 minutes.", map[string]any{"input": str("Text for its standard input (Console.ReadLine / input()), lines separated by \\n; optional")}, nil},
	{"start_app", "Build the project and keep it running in the background, for web APIs: it listens on localhost (the port in Properties/launchSettings.json or the code). Then use send_request and app_log.", map[string]any{}, nil},
	{"app_log", "What the running app printed so far (the last 64 KB).", map[string]any{}, nil},
	{"stop_app", "Stop the app started with start_app.", map[string]any{}, nil},
	{"send_request", "Send an HTTP request to the running app. Only http://localhost URLs.", map[string]any{
		"method": str("GET, POST, PUT, PATCH or DELETE"), "url": str("e.g. http://localhost:5000/todos/1"),
		"headers": map[string]any{"type": "object", "description": "Header names and values, e.g. {\"Content-Type\": \"application/json\"}", "additionalProperties": map[string]any{"type": "string"}},
		"body":    str("The request body, e.g. JSON text; optional")}, []string{"method", "url"}},
}

// call serves one request on the page's own routes.
func (s *Service) call(ctx context.Context, method, path string, body any) (int, []byte) {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, path, r)
	if err != nil {
		return 400, []byte(`{"error":"bad path"}`)
	}
	w := httptest.NewRecorder()
	s.self.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

func apiError(b []byte) string {
	var e struct{ Error string }
	if json.Unmarshal(b, &e) == nil && e.Error != "" {
		return e.Error
	}
	return strings.TrimSpace(string(b))
}

// useTool runs one tool for the agent, records it as a step and returns what the model is told.
func (s *Service) useTool(ctx context.Context, a *agentRun, name string, args map[string]any) (string, bool) {
	out, failed := s.tool(ctx, a, name, args)
	label := name
	for _, k := range []string{"path", "from", "url"} {
		if v, ok := args[k].(string); ok {
			label += " " + v
			break
		}
	}
	if m, ok := args["method"].(string); ok && name == "send_request" {
		label = "send_request " + m + " " + fmt.Sprint(args["url"])
	}
	a.add(agentStep{Kind: "tool", Tool: label, Output: clip(out, 4000), Failed: failed})
	return out, failed
}

func (s *Service) tool(ctx context.Context, a *agentRun, name string, args map[string]any) (string, bool) {
	base := "/api/code/" + url.PathEscape(a.name)
	arg := func(k string) string { v, _ := args[k].(string); return v }
	fail := func(code int, b []byte) (string, bool) { return fmt.Sprintf("error (%d): %s", code, apiError(b)), true }
	switch name {
	case "list_files":
		code, b := s.call(ctx, "GET", base+"/files", nil)
		var r struct{ Files, Dirs []string }
		if code != 200 || json.Unmarshal(b, &r) != nil {
			return fail(code, b)
		}
		if len(r.Files) == 0 {
			return "(no files)", false
		}
		return strings.Join(r.Files, "\n"), false
	case "read_file":
		code, b := s.call(ctx, "GET", base+"/file?path="+url.QueryEscape(arg("path")), nil)
		var r struct {
			Text   string
			Binary bool
			Size   int
		}
		if code != 200 || json.Unmarshal(b, &r) != nil {
			return fail(code, b)
		}
		if r.Binary {
			return fmt.Sprintf("(a binary file, %d bytes)", r.Size), false
		}
		return r.Text, false
	case "write_file":
		if code, b := s.call(ctx, "PUT", base+"/file", map[string]string{"path": arg("path"), "text": arg("content")}); code >= 300 {
			return fail(code, b)
		}
		return "written", false
	case "edit_file":
		code, b := s.call(ctx, "GET", base+"/file?path="+url.QueryEscape(arg("path")), nil)
		var r struct{ Text string }
		if code != 200 || json.Unmarshal(b, &r) != nil {
			return fail(code, b)
		}
		switch n := strings.Count(r.Text, arg("old_text")); {
		case arg("old_text") == "":
			return "error: old_text is empty; use write_file to replace the whole file", true
		case n == 0:
			return "error: old_text isn't in the file; read_file it again and copy the text exactly", true
		case n > 1:
			return fmt.Sprintf("error: old_text occurs %d times; include more lines around it so it is unique", n), true
		}
		text := strings.Replace(r.Text, arg("old_text"), arg("new_text"), 1)
		if code, b := s.call(ctx, "PUT", base+"/file", map[string]string{"path": arg("path"), "text": text}); code >= 300 {
			return fail(code, b)
		}
		return "edited", false
	case "delete_file":
		if code, b := s.call(ctx, "DELETE", base+"/file?path="+url.QueryEscape(arg("path")), nil); code >= 300 {
			return fail(code, b)
		}
		return "deleted", false
	case "move_file":
		if code, b := s.call(ctx, "POST", base+"/move", map[string]string{"from": arg("from"), "to": arg("to")}); code >= 300 {
			return fail(code, b)
		}
		return "moved", false
	case "build", "test", "run":
		code, b := s.call(ctx, "POST", base+"/run", map[string]string{"action": name, "input": arg("input"), "project": a.project})
		var st Step
		if code != 200 || json.Unmarshal(b, &st) != nil {
			return fail(code, b)
		}
		return stepText(st), st.Exit != 0 || st.TimedOut
	case "start_app":
		code, b := s.call(ctx, "POST", base+"/start", map[string]string{"project": a.project})
		var st Step
		if code != 200 || json.Unmarshal(b, &st) != nil {
			return fail(code, b)
		}
		if st.Step != "start" || st.Exit != 0 {
			return stepText(st), true
		}
		select { // its first lines: listening, or a crash
		case <-time.After(5 * time.Second):
		case <-ctx.Done():
		}
		log, running := s.appLog(a.name)
		if !running {
			return "the app stopped right away:\n" + log, true
		}
		return "started; its output so far:\n" + log, false
	case "app_log":
		log, running := s.appLog(a.name)
		if !running {
			log = "(not running)\n" + log
		}
		return log, false
	case "stop_app":
		s.stopApp(a.name)
		return "stopped", false
	case "send_request":
		var hs [][2]string
		if m, ok := args["headers"].(map[string]any); ok {
			for k, v := range m {
				hs = append(hs, [2]string{k, fmt.Sprint(v)})
			}
		}
		code, b := s.call(ctx, "POST", base+"/send", map[string]any{"method": strings.ToUpper(arg("method")), "url": arg("url"), "headers": hs, "body": arg("body")})
		var r struct {
			Status     int
			StatusText string
			Headers    [][2]string
			Body       string
		}
		if code != 200 || json.Unmarshal(b, &r) != nil {
			return fail(code, b)
		}
		var ct string
		for _, h := range r.Headers {
			if strings.EqualFold(h[0], "Content-Type") {
				ct = "\nContent-Type: " + h[1]
			}
		}
		return fmt.Sprintf("HTTP %d %s%s\n\n%s", r.Status, r.StatusText, ct, r.Body), false
	}
	return "error: no tool called " + name, true
}

func (s *Service) appLog(name string) (string, bool) {
	a := s.current()
	if a == nil || a.name != name {
		return "", false
	}
	log, _ := a.Log()
	return log, a.Running()
}

func stepText(st Step) string {
	what := map[string]string{"restore": "installing packages", "build": "build", "test": "tests", "run": "run", "start": "start"}[st.Step]
	status := "succeeded"
	switch {
	case st.TimedOut:
		status = "stopped after 5 minutes"
	case st.Exit != 0:
		status = fmt.Sprintf("failed (exit code %d)", st.Exit)
	}
	return what + " " + status + "\n" + strings.TrimSpace(st.Output)
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n/2] + fmt.Sprintf("\n… %d characters cut …\n", len(s)-n) + s[len(s)-n/2:]
}

// ---- the conversation ----

func (s *Service) system(name, src string) string {
	files, _ := sources(src)
	kind := ".NET"
	if isPython(files) {
		kind = "Python"
	}
	return fmt.Sprintf(`You are a coding agent working on %q, a %s project on the owner's phone (M30 Cloud's Code page). You act on your own, like an agent in VS Code: work out what to do, then use the tools to read and change files, build, test, run, and fix what fails, until the task is done. Don't ask for permission; ask the user only when the task is unclear. When done, reply with a short summary of what you changed and how you checked it.

- Read a file before you change it. Use edit_file for small changes and write_file for new files or rewrites.
- After changing code, build or test and fix the errors before you finish.
- Everything runs in a sandbox with no internet. Packages: list them in requirements.txt (Python) or add a PackageReference with a Version to the .csproj (.NET); the next build installs them.
- Web APIs: start_app keeps the app running; send_request calls it on localhost; app_log shows its output.

The project's files now:
%s`, name, kind, strings.Join(files, "\n"))
}

func (s *Service) agentModels(w http.ResponseWriter, r *http.Request) {
	type entry struct {
		ID        string `json:"id"`
		Label     string `json:"label"`
		Available bool   `json:"available"`
		Note      string `json:"note,omitempty"`
	}
	var out []entry
	if s.Claude != nil {
		_, _, err := s.Claude()
		for _, m := range claudeModels {
			e := entry{ID: m.ID, Label: m.Label, Available: err == nil}
			if err != nil {
				e.Note = err.Error()
			}
			out = append(out, e)
		}
	}
	local := make([]entry, len(s.Models))
	var wg sync.WaitGroup
	for i, m := range s.Models {
		local[i] = entry{ID: m.ID, Label: m.Label}
		if m.Off != nil && m.Off() {
			local[i].Note = "switched off in Settings"
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if local[i].Available = localai.Up(r.Context(), m.URL); !local[i].Available {
				local[i].Note = "not reachable: is it running?"
			}
		}()
	}
	wg.Wait()
	httpx.JSON(w, http.StatusOK, append(out, local...))
}

func (s *Service) agentOf(name string) *agentRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.agents[name]
}

func (s *Service) agentState(w http.ResponseWriter, r *http.Request, name, src string) {
	a := s.agentOf(name)
	if a == nil {
		httpx.JSON(w, http.StatusOK, map[string]any{"steps": []agentStep{}})
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	httpx.JSON(w, http.StatusOK, map[string]any{"model": a.model, "running": a.running, "steps": a.steps, "in": a.in, "out": a.out})
}

func (s *Service) agentStop(w http.ResponseWriter, r *http.Request, name, src string) {
	if a := s.agentOf(name); a != nil {
		a.mu.Lock()
		if a.cancel != nil {
			a.cancel()
		}
		a.mu.Unlock()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) agentClear(w http.ResponseWriter, r *http.Request, name, src string) {
	s.mu.Lock()
	a := s.agents[name]
	if a != nil && !a.running {
		delete(s.agents, name)
	}
	s.mu.Unlock()
	if a != nil && a.running {
		httpx.Error(w, http.StatusConflict, "the agent is still working: stop it first")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// agentAsk starts the agent on a task, continuing the conversation when the model is the same.
func (s *Service) agentAsk(w http.ResponseWriter, r *http.Request, name, src string) {
	var in struct{ Model, Prompt, Project string }
	if !httpx.Read(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Prompt) == "" {
		httpx.Error(w, http.StatusBadRequest, "tell the agent what to do")
		return
	}
	var local *Model
	for i := range s.Models {
		if s.Models[i].ID == in.Model {
			local = &s.Models[i]
		}
	}
	isClaude := false
	for _, m := range claudeModels {
		isClaude = isClaude || (m.ID == in.Model && s.Claude != nil)
	}
	if local == nil && !isClaude {
		httpx.Error(w, http.StatusBadRequest, "no such model")
		return
	}
	if local != nil && local.Off != nil && local.Off() {
		httpx.Error(w, http.StatusConflict, local.Label+" is switched off. Turn it on in Settings.")
		return
	}
	s.mu.Lock()
	for _, other := range s.agents {
		if other.running {
			s.mu.Unlock()
			httpx.Error(w, http.StatusConflict, "an agent is already working on "+other.name+": one at a time on the phone")
			return
		}
	}
	a := s.agents[name]
	if a == nil || a.model != in.Model { // another model starts a new conversation
		a = &agentRun{name: name, model: in.Model}
		if s.agents == nil {
			s.agents = map[string]*agentRun{}
		}
		s.agents[name] = a
	}
	limit := claudeLimit
	if local != nil {
		limit = localLimit
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	a.mu.Lock()
	a.running, a.cancel, a.project = true, cancel, in.Project
	a.steps = append(a.steps, agentStep{Kind: "you", Text: in.Prompt})
	a.mu.Unlock()
	s.mu.Unlock()
	go func() {
		defer cancel()
		var err error
		if local != nil {
			err = s.agentLoop(ctx, a, *local, src, in.Prompt)
		} else {
			err = s.agentClaude(ctx, a, src, in.Prompt)
		}
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			a.add(agentStep{Kind: "error", Text: fmt.Sprintf("stopped after %v", limit)})
		case ctx.Err() != nil:
			a.add(agentStep{Kind: "error", Text: "stopped"})
		case err != nil:
			a.add(agentStep{Kind: "error", Text: err.Error()})
		}
		a.mu.Lock()
		a.running, a.cancel, a.token = false, nil, ""
		a.mu.Unlock()
	}()
	w.WriteHeader(http.StatusAccepted)
}

// ---- local models: an OpenAI-style tool loop against llama-server ----

func openAITools() []map[string]any {
	var out []map[string]any
	for _, t := range tools {
		params := map[string]any{"type": "object", "properties": t.Props}
		if t.Required != nil {
			params["required"] = t.Required
		}
		out = append(out, map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.Desc, "parameters": params}})
	}
	return out
}

func (s *Service) agentLoop(ctx context.Context, a *agentRun, m Model, src, prompt string) error {
	a.mu.Lock()
	if len(a.msgs) == 0 {
		a.msgs = []map[string]any{{"role": "system", "content": s.system(a.name, src)}}
	}
	a.msgs = append(a.msgs, map[string]any{"role": "user", "content": prompt})
	a.mu.Unlock()
	room := max(m.Context, 8192)
	maxOut := min(room/4*3, 30000) // characters of one tool's output: about a quarter of its context
	for round := 0; round < maxRounds; round++ {
		fit(a, room)
		req := map[string]any{"messages": a.msgs, "tools": openAITools()}
		if m.NoThink {
			req["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
		}
		msg, in, out, err := chat(ctx, m, req)
		if err != nil {
			return err
		}
		usage.Add(m.ID, in, out)
		a.mu.Lock()
		a.in, a.out = a.in+in, a.out+out
		a.msgs = append(a.msgs, msg)
		a.mu.Unlock()
		if text, _ := msg["content"].(string); strings.TrimSpace(text) != "" {
			a.add(agentStep{Kind: "text", Text: strings.TrimSpace(text)})
		}
		calls, _ := msg["tool_calls"].([]any)
		if len(calls) == 0 {
			return nil
		}
		for _, c := range calls {
			cm, _ := c.(map[string]any)
			fn, _ := cm["function"].(map[string]any)
			name, _ := fn["name"].(string)
			var args map[string]any
			out := ""
			if raw, _ := fn["arguments"].(string); json.Unmarshal([]byte(cmpStr(raw, "{}")), &args) != nil {
				out = "error: the arguments aren't valid JSON"
				a.add(agentStep{Kind: "tool", Tool: name, Output: out, Failed: true})
			} else {
				out, _ = s.useTool(ctx, a, name, args)
			}
			a.mu.Lock()
			a.msgs = append(a.msgs, map[string]any{"role": "tool", "tool_call_id": cm["id"], "content": clip(out, maxOut)})
			a.mu.Unlock()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return fmt.Errorf("stopped after %d rounds of tool calls", maxRounds)
}

func cmpStr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// fit keeps the conversation within about two thirds of the model's context (a token is about 3.5 characters
// of code), dropping the oldest tool outputs first.
// shortcut: counts characters, not tokens; use llama-server's /tokenize if models still overflow.
func fit(a *agentRun, tokens int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	size := func() int {
		n := 0
		for _, m := range a.msgs {
			b, _ := json.Marshal(m)
			n += len(b)
		}
		return n
	}
	budget := tokens * 7 / 3 // two thirds of it, in characters
	for i := range a.msgs[:max(len(a.msgs)-2, 0)] {
		if size() <= budget {
			return
		}
		if a.msgs[i]["role"] == "tool" && a.msgs[i]["content"] != "(dropped to save room)" {
			a.msgs[i]["content"] = "(dropped to save room)"
		}
	}
}

// chat sends one request and returns the assistant's message as sent back (content and tool_calls).
func chat(ctx context.Context, m Model, req map[string]any) (map[string]any, int, int, error) {
	body, _ := json.Marshal(req)
	hr, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(m.URL, "/")+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, 0, 0, err
	}
	hr.Header.Set("Content-Type", "application/json")
	if m.Key != "" {
		hr.Header.Set("Authorization", "Bearer "+m.Key)
	}
	res, err := http.DefaultClient.Do(hr)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("%s: %v", m.Label, err)
	}
	defer res.Body.Close()
	var r struct {
		Choices []struct {
			Message map[string]any `json:"message"`
		} `json:"choices"`
		Usage struct {
			In  int `json:"prompt_tokens"`
			Out int `json:"completion_tokens"`
		} `json:"usage"`
		Error struct{ Message string } `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return nil, 0, 0, fmt.Errorf("%s: unreadable answer (HTTP %d)", m.Label, res.StatusCode)
	}
	if res.StatusCode != 200 || len(r.Choices) == 0 {
		return nil, 0, 0, fmt.Errorf("%s: HTTP %d: %s", m.Label, res.StatusCode, r.Error.Message)
	}
	msg := map[string]any{"role": "assistant", "content": r.Choices[0].Message["content"]}
	if tc, ok := r.Choices[0].Message["tool_calls"]; ok && tc != nil {
		msg["tool_calls"] = tc
	}
	return msg, r.Usage.In, r.Usage.Out, nil
}

// ---- Claude: the Claude Code CLI, its own tools off, ours over MCP ----

func (s *Service) agentClaude(ctx context.Context, a *agentRun, src, prompt string) error {
	bin, token, err := s.Claude()
	if err != nil {
		return err
	}
	key := make([]byte, 24)
	rand.Read(key)
	a.mu.Lock()
	a.token = hex.EncodeToString(key)
	cfg, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"m30": map[string]string{"type": "http", "url": strings.TrimRight(s.Self, "/") + "/api/code-mcp/" + a.token}}})
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--model", a.model,
		"--tools", "", "--mcp-config", string(cfg), "--strict-mcp-config", "--allowedTools", "mcp__m30",
		"--system-prompt", s.system(a.name, src), "--setting-sources", "project", "--disable-slash-commands"}
	if a.session != "" {
		args = append(args, "--resume", a.session)
	}
	a.mu.Unlock()
	home := filepath.Join(s.Work, "agent") // an empty folder: no CLAUDE.md or settings to pick up
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir, cmd.Stdin = home, strings.NewReader(prompt)
	cmd.Env = append(os.Environ(), "CLAUDE_CODE_OAUTH_TOKEN="+token)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	type event struct {
		Type, Subtype, Result string
		IsError               bool   `json:"is_error"`
		Session               string `json:"session_id"`
		Message               struct {
			Content []struct{ Type, Text string } `json:"content"`
		} `json:"message"`
		Models map[string]struct {
			In         int `json:"inputTokens"`
			Out        int `json:"outputTokens"`
			CacheRead  int `json:"cacheReadInputTokens"`
			CacheWrite int `json:"cacheCreationInputTokens"`
		} `json:"modelUsage"`
	}
	done := false
	for sc.Scan() {
		var ev event
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		if ev.Session != "" {
			a.mu.Lock()
			a.session = ev.Session
			a.mu.Unlock()
		}
		switch ev.Type {
		case "assistant":
			for _, c := range ev.Message.Content {
				if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
					a.add(agentStep{Kind: "text", Text: strings.TrimSpace(c.Text)})
				}
			}
		case "result":
			done = true
			for m, u := range ev.Models {
				usage.Add(m, u.In+u.CacheRead+u.CacheWrite, u.Out)
				a.mu.Lock()
				a.in, a.out = a.in+u.In+u.CacheRead+u.CacheWrite, a.out+u.Out
				a.mu.Unlock()
			}
			if ev.IsError {
				err = errors.New("claude: " + cmpStr(ev.Result, ev.Subtype))
			}
		}
	}
	if werr := cmd.Wait(); werr != nil && !done && ctx.Err() == nil {
		log.Printf("code agent: claude: %v: %s", werr, clip(errb.String(), 2000))
		return fmt.Errorf("claude: %v: %s", werr, clip(strings.TrimSpace(errb.String()), 500))
	}
	return err
}

// mcp serves the agent's tools to the Claude Code CLI (MCP over HTTP: JSON-RPC, one message a request). The
// token in the URL is the access, valid while that agent works; only this machine may call.
func (s *Service) mcp(w http.ResponseWriter, r *http.Request) {
	// Tailscale hands tailnet traffic to localhost too, so this check is only a first fence: the token is the lock.
	if ip, _, _ := net.SplitHostPort(r.RemoteAddr); !net.ParseIP(ip).IsLoopback() {
		httpx.Error(w, http.StatusForbidden, "local only")
		return
	}
	var a *agentRun
	s.mu.Lock()
	for _, x := range s.agents {
		x.mu.Lock()
		if x.token != "" && x.token == r.PathValue("token") {
			a = x
		}
		x.mu.Unlock()
	}
	s.mu.Unlock()
	if a == nil {
		httpx.Error(w, http.StatusNotFound, "no such agent")
		return
	}
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad JSON-RPC")
		return
	}
	if len(req.ID) == 0 { // a notification
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var result any
	var rpcErr map[string]any
	switch req.Method {
	case "initialize":
		var p struct {
			Version string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		result = map[string]any{"protocolVersion": cmpStr(p.Version, "2025-06-18"), "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]string{"name": "m30-code", "version": "1"}}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		var list []map[string]any
		for _, t := range tools {
			schema := map[string]any{"type": "object", "properties": t.Props}
			if t.Required != nil {
				schema["required"] = t.Required
			}
			list = append(list, map[string]any{"name": t.Name, "description": t.Desc, "inputSchema": schema})
		}
		result = map[string]any{"tools": list}
	case "tools/call":
		var p struct {
			Name string         `json:"name"`
			Args map[string]any `json:"arguments"`
		}
		json.Unmarshal(req.Params, &p)
		out, failed := s.useTool(r.Context(), a, p.Name, p.Args)
		result = map[string]any{"content": []map[string]string{{"type": "text", "text": clip(out, claudeOutput)}}, "isError": failed}
	default:
		rpcErr = map[string]any{"code": -32601, "message": "no such method: " + req.Method}
	}
	resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		resp["result"] = result
	}
	httpx.JSON(w, http.StatusOK, resp)
}
