package pycoach

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"m30cloud/internal/auth"
	"m30cloud/internal/sandbox"
)

// localExec runs Python without the sandbox user (not present on a dev machine or CI).
func localExec(ctx context.Context, code, stdin string) (sandbox.Result, error) {
	py, err := exec.LookPath(cmp.Or(os.Getenv("M30_PYTHON"), "python3"))
	if err != nil {
		return sandbox.Result{}, err
	}
	cmd := exec.CommandContext(ctx, py, "-I", "-X", "utf8", "-c", code)
	cmd.Stdin = strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	r := sandbox.Result{Output: out.String()}
	if ee, ok := err.(*exec.ExitError); ok {
		r.Exit, err = ee.ExitCode(), nil
	}
	return r, err
}

type api struct {
	t     *testing.T
	mux   *http.ServeMux
	admin bool
}

func newAPI(t *testing.T) *api {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	a := &api{t: t, mux: http.NewServeMux(), admin: true}
	s := &Service{Dir: t.TempDir(), Exec: localExec}
	s.Routes(a.mux, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{Name: "u", Admin: a.admin})))
		})
	})
	return a
}

func (a *api) do(method, path string, body any, out any) int {
	a.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	w := httptest.NewRecorder()
	a.mux.ServeHTTP(w, httptest.NewRequest(method, path, rd))
	if out != nil && w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			a.t.Fatalf("%s %s: %v: %s", method, path, err, w.Body)
		}
	}
	return w.Code
}

func TestCourseFlow(t *testing.T) {
	a := newAPI(t)
	var o Overview
	if c := a.do("GET", "/api/python", nil, &o); c != 200 || o.Total != len(topics) || o.Done != 0 || o.Next != topics[0].ID || o.Goal != dayGoal {
		t.Fatalf("overview: %d %+v", c, o)
	}
	raw0 := httptest.NewRecorder()
	a.mux.ServeHTTP(raw0, httptest.NewRequest("GET", "/api/python", nil))
	if strings.Contains(raw0.Body.String(), "null") {
		t.Fatalf("the overview has a null where the page expects a list: %s", raw0.Body)
	}
	for _, ar := range o.Areas {
		if ar.Score != -1 {
			t.Errorf("area %s has a score before any answer", ar.Key)
		}
	}

	// A topic carries what the page needs to mark mcq and output questions offline, but never the hidden tests.
	var tv topicView
	id := "basics"
	a.do("GET", "/api/python/topics/"+id, nil, &tv)
	if len(tv.Quiz) != len(byID[id].Quiz) || tv.Need != need(byID[id]) || tv.Status != "new" {
		t.Fatalf("topic: %+v", tv)
	}
	for _, q := range tv.Quiz {
		if q.Answered || q.Explain == "" {
			t.Fatalf("topic opened with a question already answered, or without its explanation: %+v", q)
		}
		if (q.Kind == "mcq" || q.Kind == "output") && q.Answer == "" {
			t.Fatalf("the page needs the answer to mark %s questions offline: %+v", q.Kind, q)
		}
	}
	raw := httptest.NewRecorder()
	a.mux.ServeHTTP(raw, httptest.NewRequest("GET", "/api/python/topics/"+id, nil))
	for _, q := range byID[id].Quiz {
		if q.Tests != "" && strings.Contains(raw.Body.String(), strings.Split(q.Tests, "\n")[0]) {
			t.Fatal("the hidden tests were sent to the browser")
		}
	}

	answer := func(qid, given string) Result {
		var r Result
		if c := a.do("POST", "/api/python/answer", map[string]string{"topic": id, "id": qid, "given": given}, &r); c != 200 {
			t.Fatalf("answer %s: %d", qid, c)
		}
		return r
	}
	var rights []string // the right answer for each question
	for _, q := range byID[id].Quiz {
		switch q.Kind {
		case "mcq", "output":
			rights = append(rights, q.Answer)
		default:
			rights = append(rights, q.Model)
		}
	}
	// a wrong answer is marked wrong and shows the right one
	q0 := byID[id].Quiz[0]
	if r := answer(q0.ID, "Z"); r.Correct || r.Answer != q0.Answer || r.Explain == "" || r.Right != 0 {
		t.Fatalf("wrong mcq: %+v", r)
	}
	// a wrong code answer is run against the tests and fails
	var codeQ Question
	for _, q := range byID[id].Quiz {
		if q.Kind == "code" {
			codeQ = q
		}
	}
	if r := answer(codeQ.ID, "def clamp(x, lo, hi):\n    return x\n"); r.Correct || r.Output == "" {
		t.Fatalf("wrong code: %+v", r)
	}
	// answer everything right: the topic completes at the pass mark
	done := false
	for i, q := range byID[id].Quiz {
		r := answer(q.ID, rights[i])
		if !r.Correct {
			t.Fatalf("%s should be right: %+v", q.ID, r)
		}
		done = done || r.Done
	}
	if !done {
		t.Fatal("the topic never completed")
	}
	a.do("GET", "/api/python", nil, &o)
	if o.Done != 1 || o.Answers != len(byID[id].Quiz)+2 || o.Streak != 1 || o.Today != o.Answers || len(o.Recent) == 0 {
		t.Fatalf("after: %+v", o)
	}
	for _, ar := range o.Areas {
		if ar.Key == "language" && (ar.Score < 50 || ar.N < minShown || ar.Done != 1) {
			t.Errorf("language area: %+v", ar)
		}
	}
	if o.Next == id {
		t.Errorf("next is still the finished topic")
	}

	// retry clears the round but the topic stays done
	a.do("POST", "/api/python/topics/"+id+"/retry", nil, &tv)
	if tv.Answered != 0 || tv.Status != "done" {
		t.Fatalf("retry: %+v", tv)
	}
	if c := a.do("POST", "/api/python/answer", map[string]string{"topic": id, "id": "nope", "given": "x"}, nil); c != 404 {
		t.Errorf("unknown question: %d", c)
	}
	if c := a.do("POST", "/api/python/answer", map[string]string{"topic": id, "id": q0.ID, "given": " "}, nil); c != 400 {
		t.Errorf("empty answer: %d", c)
	}
}

func TestPassMark(t *testing.T) {
	for n, want := range map[int]int{3: 3, 5: 4, 6: 5, 7: 6, 10: 8} {
		if got := need(&Topic{Quiz: make([]Question, n)}); got != want {
			t.Errorf("need(%d) = %d, want %d", n, got, want)
		}
	}
}

func TestCheckAndRun(t *testing.T) {
	a := newAPI(t)
	var chk struct{ Errors []SyntaxError }
	if c := a.do("POST", "/api/python/check", map[string]string{"code": "def f(:\n    pass\n"}, &chk); c != 200 || len(chk.Errors) != 1 || chk.Errors[0].Line != 1 {
		t.Fatalf("syntax error not found: %d %+v", c, chk)
	}
	if c := a.do("POST", "/api/python/check", map[string]string{"code": "x = 1\nprint(x)\n"}, &chk); c != 200 || len(chk.Errors) != 0 {
		t.Fatalf("valid code: %d %+v", c, chk)
	}
	if c := a.do("POST", "/api/python/check", map[string]string{"code": "return 5\n"}, &chk); c != 200 || len(chk.Errors) != 1 {
		t.Fatalf("return outside a function should be found at compile time: %+v", chk)
	}
	var res sandbox.Result
	if c := a.do("POST", "/api/python/run", map[string]string{"code": "print(input().upper())", "stdin": "hi\n"}, &res); c != 200 || strings.TrimSpace(res.Output) != "HI" || res.Exit != 0 {
		t.Fatalf("run: %d %+v", c, res)
	}
	if c := a.do("POST", "/api/python/run", map[string]string{"code": "x\x00y"}, nil); c != 400 {
		t.Errorf("NUL byte: %d", c)
	}
	if c := a.do("POST", "/api/python/run", map[string]string{"code": strings.Repeat("x", maxCode+1)}, nil); c != 400 {
		t.Errorf("too long: %d", c)
	}
	a.admin = false
	if c := a.do("GET", "/api/python", nil, nil); c != 403 {
		t.Errorf("non-admin: %d", c)
	}
	if c := a.do("POST", "/api/python/run", map[string]string{"code": "print(1)"}, nil); c != 403 {
		t.Errorf("non-admin run: %d", c)
	}
}

func TestLooseOutput(t *testing.T) {
	for _, c := range [][2]string{{"{'aa':2, 'cc':2}", "{'aa': 2, 'cc': 2}"}, {"[1,2 , 3]", "[1, 2, 3]"}, {" a  b \n", "a b"}} {
		if Loose(c[0]) != Loose(c[1]) {
			t.Errorf("%q should match %q", c[0], c[1])
		}
	}
	if Loose("a b") == Loose("ab") || Loose("1 2") == Loose("12") {
		t.Error("a missing space between words must still be wrong")
	}
}
