package jobhunter

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const pdf = `Ann Example
Backend Developer
Pune | ann@example.com
Summary
Builds reliable services for shops and banks.
Skills
Languages: Go, Python
Experience
Acme GmbH - Senior Developer Jan 2020 – Present
Built the payment service that handles 300 orders a minute.
Moved the reports to PostgreSQL and cut their time in
half.
Education
BSc Computer Science, Pune University 2012`

const parsed = `{"name":"Ann Example","headline":"Backend Developer","contact":["Pune","ann@example.com"],"links":[],
"summary":"Builds reliable services for shops and banks.","skills":[{"label":"Languages","items":"Go, Python"}],
"experience":[{"company":"Acme GmbH","role":"Senior Developer","location":"","period":"Jan 2020 - Present","bullets":["Built the payment service that handles 300 orders a minute.","Moved the reports to PostgreSQL and cut their time in half."]}],
"projects":[],"education":[{"degree":"BSc Computer Science","school":"Pune University","period":"2012"}]}`

type listed struct {
	List        []savedResume
	Busy, Error string
}

func TestSwitchResume(t *testing.T) {
	s, h, dir := setup(t)
	master := filepath.Join(dir, "resume.json")
	_ = os.WriteFile(master, []byte(`{"name":"Old","headline":"H"}`), 0o600)
	tries := 0
	s.Claude = func(_ context.Context, _, prompt string) (string, int, int, error) {
		if tries++; tries == 1 {
			return strings.Replace(parsed, "Go, Python", "Go, Python, Kubernetes", 1), 0, 0, nil // made up: refused, asked again
		}
		if !strings.Contains(prompt, "kubernetes") {
			t.Error("the second try isn't told what was wrong")
		}
		return "Here it is:\n```json\n" + parsed + "\n```", 0, 0, nil
	}
	get := func() (l listed) {
		for range 200 {
			l = listed{}
			if err := json.Unmarshal(do(h, true, "GET", "/api/jobhunter/resumes", "").Body.Bytes(), &l); err != nil {
				t.Fatal(err)
			}
			if l.Busy == "" {
				return l
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("still busy")
		return
	}
	if l := get(); len(l.List) != 1 || !l.List[0].Active || l.List[0].Name != "Original resume" {
		t.Fatalf("the resume from before isn't listed: %+v", l)
	}
	body, _ := json.Marshal(map[string]string{"name": "new.pdf", "text": pdf})
	if rr := do(h, true, "POST", "/api/jobhunter/resumes", string(body)); rr.Code != 202 {
		t.Fatalf("add: %d %s", rr.Code, rr.Body)
	}
	l := get()
	if len(l.List) != 2 || l.Error != "" || l.List[1].Active || tries != 2 {
		t.Fatalf("after adding (%d tries): %+v", tries, l)
	}
	if b, _ := os.ReadFile(master); !strings.Contains(string(b), "Old") {
		t.Fatal("adding must not switch yet")
	}
	_ = os.WriteFile(master, []byte(`{"name":"Old","headline":"edited by hand"}`), 0o600)
	old, neu := l.List[0].ID, l.List[1].ID
	if rr := do(h, true, "DELETE", "/api/jobhunter/resumes?id="+old, ""); rr.Code != 409 {
		t.Fatalf("the one in use can be deleted: %d", rr.Code)
	}
	if rr := do(h, true, "PUT", "/api/jobhunter/resumes", `{"id":"`+neu+`"}`); rr.Code != 204 {
		t.Fatalf("use: %d %s", rr.Code, rr.Body)
	}
	var r Resume
	b, _ := os.ReadFile(master)
	if json.Unmarshal(b, &r) != nil || r.Name != "Ann Example" || len(r.Experience[0].Bullets) != 2 || r.Skills[0].Items != "Go, Python" {
		t.Fatalf("resume.json: %s", b)
	}
	if do(h, true, "PUT", "/api/jobhunter/resumes", `{"id":"`+old+`"}`); !func() bool { b, _ := os.ReadFile(master); return strings.Contains(string(b), "edited by hand") }() {
		t.Fatal("a hand-made change was lost by switching there and back")
	}
	if rr := do(h, true, "DELETE", "/api/jobhunter/resumes?id="+neu, ""); rr.Code != 204 || len(get().List) != 1 {
		t.Fatalf("delete: %d", rr.Code)
	}
	for _, id := range []string{"", "../config", "zz"} {
		if rr := do(h, true, "DELETE", "/api/jobhunter/resumes?id="+id, ""); rr.Code != 400 {
			t.Errorf("delete %q: %d", id, rr.Code)
		}
	}
	for _, m := range []string{"GET", "POST", "PUT", "DELETE"} {
		if rr := do(h, false, m, "/api/jobhunter/resumes", "{}"); rr.Code != 403 {
			t.Errorf("non-admin %s: %d", m, rr.Code)
		}
	}
	s.Claude = func(context.Context, string, string) (string, int, int, error) { return "", 0, 0, errors.New("limit") }
	do(h, true, "POST", "/api/jobhunter/resumes", string(body))
	if l := get(); len(l.List) != 1 || !strings.Contains(l.Error, "limit") {
		t.Fatalf("a failure isn't shown: %+v", l)
	}
}

func TestCheckParsed(t *testing.T) {
	try := func(f func(*Resume)) error {
		var r Resume
		if err := json.Unmarshal([]byte(parsed), &r); err != nil {
			t.Fatal(err)
		}
		f(&r)
		return checkParsed(&r, pdf)
	}
	if err := try(func(*Resume) {}); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func(*Resume){
		"number": func(r *Resume) {
			r.Experience[0].Bullets[0] = "Built the payment service that handles 900 orders a minute."
		},
		"period":   func(r *Resume) { r.Experience[0].Period = "Jan 2018 - Present" },
		"company":  func(r *Resume) { r.Experience[0].Company = "Google" },
		"left out": func(r *Resume) { r.Experience[0].Bullets = nil },
		"no name":  func(r *Resume) { r.Name = "" },
	} {
		if try(f) == nil {
			t.Error(name + " not noticed")
		}
	}
}
