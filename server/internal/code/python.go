package code

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"m30cloud/internal/sandbox"
)

// Python projects have no project file: a folder with .py files. Run starts main.py (or the file picked next to
// Run), Test runs unittest (pytest when requirements.txt installs it), Build compiles every file to find syntax
// errors. Packages in requirements.txt go into .venv in the build folder, the only step with network, and only
// when that file changed: like NuGet restore.

var pyApp = map[string]string{
	"main.py": `def greet(name: str) -> str:
    return f"Hello, {name}!"


if __name__ == "__main__":
    try:
        name = input()          # reads a line from the Input tab
    except EOFError:            # nothing was typed there
        name = "world"
    print(greet(name or "world"))
`,
	"test_main.py": `import unittest

from main import greet


class GreetTest(unittest.TestCase):
    def test_greet(self):
        self.assertEqual(greet("Ann"), "Hello, Ann!")


if __name__ == "__main__":
    unittest.main()
`,
	"requirements.txt": "# Packages from PyPI, one per line (e.g. requests==2.32.3).\n# They are installed into .venv the next time you run, build or test after this file changes.\n",
}

// pyAPI is a small FastAPI web API: Start runs it, api.http tries it, the tests call it in-process.
var pyAPI = map[string]string{
	"main.py": `from fastapi import FastAPI, HTTPException
from pydantic import BaseModel
import uvicorn

app = FastAPI(title="Todo API")


class TodoIn(BaseModel):
    title: str
    done: bool = False


class Todo(TodoIn):
    id: int


todos: dict[int, Todo] = {}


@app.get("/todos")
def list_todos() -> list[Todo]:
    return list(todos.values())


@app.post("/todos", status_code=201)
def add_todo(todo: TodoIn) -> Todo:
    new = Todo(id=max(todos, default=0) + 1, **todo.model_dump())
    todos[new.id] = new
    return new


@app.get("/todos/{todo_id}")
def get_todo(todo_id: int) -> Todo:
    if todo_id not in todos:
        raise HTTPException(status_code=404, detail="no such todo")
    return todos[todo_id]


@app.delete("/todos/{todo_id}", status_code=204)
def delete_todo(todo_id: int) -> None:
    if todos.pop(todo_id, None) is None:
        raise HTTPException(status_code=404, detail="no such todo")


if __name__ == "__main__":
    # Start runs this; api.http sends requests to it.
    uvicorn.run(app, host="127.0.0.1", port=8000)
`,
	"test_main.py": `import unittest

from fastapi.testclient import TestClient

from main import app, todos


class TodoApiTest(unittest.TestCase):
    def setUp(self):
        todos.clear()
        self.client = TestClient(app)

    def test_add_and_get(self):
        r = self.client.post("/todos", json={"title": "write tests"})
        self.assertEqual(r.status_code, 201)
        self.assertEqual(self.client.get(f"/todos/{r.json()['id']}").json()["title"], "write tests")

    def test_missing(self):
        self.assertEqual(self.client.get("/todos/99").status_code, 404)


if __name__ == "__main__":
    unittest.main()
`,
	"api.http": `@host = http://localhost:8000

GET {{host}}/todos

###

POST {{host}}/todos
Content-Type: application/json

{"title": "Try the API from the phone"}

###

GET {{host}}/todos/1

###

DELETE {{host}}/todos/1
`,
	"requirements.txt": "# Installed into .venv the first time you start, build or test after this file changes.\nfastapi\nuvicorn\nhttpx  # for fastapi.testclient in the tests\n",
}

// The checker compiles every file without running anything; messages look like the C# compiler's.
const pyCheck = `import pathlib, sys
files = [p for p in sorted(pathlib.Path(".").rglob("*.py")) if ".venv" not in p.parts]
bad = 0
for p in files:
    try:
        compile(p.read_bytes(), p.as_posix(), "exec")
    except SyntaxError as e:
        bad += 1
        print(f"{p.as_posix()}({e.lineno},{e.offset}): error: {e.msg}")
print(f"{len(files)} file(s) checked, {bad} with errors")
sys.exit(1 if bad else 0)
`

// isPython says a project is Python: .py files and no .NET project or solution.
func isPython(files []string) bool {
	py := false
	for _, f := range files {
		ext := strings.ToLower(path.Ext(f))
		if strings.HasSuffix(ext, "proj") || ext == ".sln" || ext == ".slnx" {
			return false
		}
		py = py || ext == ".py"
	}
	return py
}

func testFile(f string) bool {
	b := path.Base(f)
	return strings.HasPrefix(b, "test_") || strings.HasSuffix(b, "_test.py")
}

// pyEntry picks the file Run starts: the one asked for, else main.py, app.py or __main__.py at the top, else the
// only top-level file that isn't a test.
func pyEntry(files []string, want string) (string, error) {
	if want != "" {
		if rel, err := relPath(want); err == nil && strings.HasSuffix(rel, ".py") && slices.Contains(files, rel) {
			return rel, nil
		}
	}
	for _, f := range []string{"main.py", "app.py", "__main__.py"} {
		if slices.Contains(files, f) {
			return f, nil
		}
	}
	var top []string
	for _, f := range files {
		if strings.HasSuffix(f, ".py") && !strings.Contains(f, "/") && !testFile(f) {
			top = append(top, f)
		}
	}
	switch len(top) {
	case 1:
		return top[0], nil
	case 0:
		return "", errors.New("nothing to run: add a main.py")
	}
	return "", errors.New("pick which file to run (next to Run): " + strings.Join(top, ", "))
}

// hasPackages says requirements.txt names at least one package (not just comments).
func hasPackages(req []byte) bool {
	for _, l := range strings.Split(string(req), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			return true
		}
	}
	return false
}

func (s *Service) pyOpts(dir string, net bool, stdin string) sandbox.Opts {
	return sandbox.Opts{Dir: dir, Net: net, Timeout: limit, Procs: 256, Stdin: stdin, Env: []string{
		"PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1", "PYTHONUTF8=1",
		"PIP_CACHE_DIR=" + filepath.Join(s.Work, "pip"), "PIP_DISABLE_PIP_VERSION_CHECK=1", "PIP_NO_INPUT=1",
	}}
}

// runPython installs requirements.txt when it changed, then builds (syntax check), runs or tests the project.
func (s *Service) runPython(ctx context.Context, name, src, action, project, input string, files []string) (Step, error) {
	py, err := sandbox.Python()
	if err != nil {
		return Step{}, err
	}
	var args []string
	switch action {
	case "run":
		file, err := pyEntry(files, project)
		if err != nil {
			return Step{action, sandbox.Result{Output: err.Error(), Exit: -1}}, nil
		}
		args = []string{file}
	case "test":
		args = []string{"-m", "unittest", "discover", "-v"}
	default:
		args = []string{"-c", pyCheck}
	}
	if err := sandbox.Own(filepath.Join(s.Work, "pip")); err != nil {
		return Step{}, err
	}
	work, err := s.sync(name, src)
	if err != nil {
		return Step{}, err
	}
	venv := filepath.Join(work, ".venv")
	if req, _ := os.ReadFile(filepath.Join(src, "requirements.txt")); hasPackages(req) {
		sum := sha256.Sum256(req)
		hash, mark := hex.EncodeToString(sum[:]), filepath.Join(venv, "m30-requirements.sha256")
		if old, _ := os.ReadFile(mark); string(old) != hash {
			res, err := sandbox.Run(ctx, s.pyOpts(work, false, ""), py, "-m", "venv", "--clear", ".venv")
			if err == nil && res.Exit == 0 && !res.TimedOut {
				res, err = sandbox.Run(ctx, s.pyOpts(work, true, ""), filepath.Join(venv, "bin", "python"), "-m", "pip", "install", "-q", "-r", "requirements.txt")
			}
			if err != nil || res.Exit != 0 || res.TimedOut {
				return Step{"restore", tidy(res, work)}, err
			}
			if err := os.WriteFile(mark, []byte(hash), 0o644); err != nil {
				return Step{}, err
			}
		}
		py = filepath.Join(venv, "bin", "python")
		if _, err := os.Stat(filepath.Join(venv, "bin", "pytest")); err == nil && action == "test" {
			args = []string{"-m", "pytest", "-p", "no:cacheprovider"}
		}
	}
	res, err := sandbox.Run(ctx, s.pyOpts(work, false, input), py, args...)
	return Step{action, tidy(res, work)}, err
}

// createPython writes a Python template (python or pyapi) into a new project's source folder.
func createPython(src, template string) error {
	files := pyApp
	if template == "pyapi" {
		files = pyAPI
	}
	for f, text := range files {
		if err := os.MkdirAll(src, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(src, f), []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}
