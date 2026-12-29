package pycoach

import (
	"bytes"
	"cmp"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// python3 runs src like the sandbox does (without its user and limits). Skips the test where Python is too old.
func python(t *testing.T, src string) (string, int) {
	t.Helper()
	if runtime.GOOS == "windows" { // the course is for the phone's Debian: Windows prints \ in paths and has no time zone data
		t.Skip("the course's outputs are for Linux")
	}
	py, err := exec.LookPath(cmp.Or(os.Getenv("M30_PYTHON"), "python3"))
	if err != nil {
		t.Skip("no python3 on this machine")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, py, "-I", "-X", "utf8", "-c", src)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return out.String(), code
}

type fenced struct{ info, body string }

// fences lists a markdown text's code blocks in order.
func fences(md string) []fenced {
	var out []fenced
	var cur *fenced
	for _, l := range strings.Split(md, "\n") {
		if strings.HasPrefix(l, "```") {
			if cur == nil {
				cur = &fenced{info: strings.TrimSpace(l[3:])}
			} else {
				out = append(out, *cur)
				cur = nil
			}
			continue
		}
		if cur != nil {
			cur.body += l + "\n"
		}
	}
	return out
}

// Every example in the course must run, every shown output must be what it prints, every "what does this print"
// question must have the right answer, and every code question's model answer must pass its own tests (and an empty
// answer must not). A lesson that lies is worse than none.
func TestContent(t *testing.T) {
	if len(topics) == 0 {
		t.Fatal("no topics")
	}
	for _, tp := range topics {
		t.Run(tp.ID, func(t *testing.T) {
			fs := fences(tp.Lesson)
			for i, f := range fs {
				if f.info != "python" {
					continue
				}
				out, code := python(t, f.body)
				if code != 0 {
					t.Errorf("lesson example %d fails:\n%s\n%s", i+1, f.body, out)
					continue
				}
				if i+1 < len(fs) && fs[i+1].info == "output" && Normalize(out) != Normalize(fs[i+1].body) {
					t.Errorf("lesson example %d prints\n%s\nbut the lesson shows\n%s", i+1, out, fs[i+1].body)
				}
			}
			for _, q := range tp.Quiz {
				switch q.Kind {
				case "output":
					qf := fences(q.Q)
					if len(qf) == 0 || qf[0].info != "python" {
						t.Errorf("%s: an output question needs a python block", q.ID)
						continue
					}
					if out, code := python(t, qf[0].body); code != 0 || Normalize(out) != q.Answer {
						t.Errorf("%s: prints %q (exit %d), the answer says %q", q.ID, out, code, q.Answer)
					}
				case "code":
					if out, code := python(t, q.Model+"\n\n\n"+q.Tests); code != 0 {
						t.Errorf("%s: the model answer fails its tests:\n%s", q.ID, out)
					}
					if _, code := python(t, "pass\n\n\n"+q.Tests); code == 0 {
						t.Errorf("%s: the tests pass with no answer at all", q.ID)
					}
				case "mcq":
					if n := len(q.Choices); n < 3 || n > 5 {
						t.Errorf("%s: %d choices", q.ID, n)
					}
				}
				if q.Explain == "" {
					t.Errorf("%s: no explanation", q.ID)
				}
			}
		})
	}
}

func TestParse(t *testing.T) {
	src := "---\nid: x\ntrack: core\ntitle: X\narea: language\n---\nLesson\n\n## Quiz\n\n### mcq\nQ1?\n- [ ] a\n- [x] b\n- [ ] c\n> why\n\n### output\nWhat?\n```python\nprint(1)\n```\n= 1\n> why\n\n### code\nWrite f.\n```python test\nassert f() == 1\n```\n```python model\ndef f():\n    return 1\n```\n> why\n"
	if _, err := parseTopic(src); err != nil {
		t.Fatalf("a 3-question topic should parse: %v", err)
	}
	if _, err := parseTopic(strings.Replace(src, "### code", "### nope", 1)); err == nil {
		t.Fatal("an unknown kind should be refused")
	}
	q, err := parseQuiz("x", strings.Split(strings.SplitN(src, "## Quiz\n", 2)[1], "\n"))
	if err != nil || len(q) != 3 {
		t.Fatalf("quiz: %v %d", err, len(q))
	}
	if q[0].Answer != "B" || q[0].Choices[1] != "b" || q[0].Explain != "why" {
		t.Errorf("mcq: %+v", q[0])
	}
	if q[1].Answer != "1" || !strings.Contains(q[1].Q, "print(1)") {
		t.Errorf("output: %+v", q[1])
	}
	if q[2].Tests != "assert f() == 1" || !strings.Contains(q[2].Model, "return 1") || strings.Contains(q[2].Q, "assert") {
		t.Errorf("code: %+v", q[2])
	}
	for _, bad := range []string{"### mcq\nQ?\n- [ ] a\n- [ ] b\n- [ ] c\n", "### output\nQ?\n", "### code\nQ?\n", "### nope\nQ\n"} {
		if _, err := parseQuiz("x", strings.Split(bad, "\n")); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}
