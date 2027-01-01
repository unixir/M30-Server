package career

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"m30cloud/internal/auth"
)

// fakeAI answers each kind of request the way Claude would, and records the prompts.
func fakeAI(prompts *[]string) func(context.Context, string, string) (string, int, int, error) {
	n := 0
	return func(_ context.Context, system, prompt string) (string, int, int, error) {
		*prompts = append(*prompts, prompt)
		switch system {
		case planSystem:
			return "Here you go:\n```json\n" + `{"topics":[{"name":"EF Core","why":"data access","level":1},{"name":"C#","why":"core","level":7}],"lacking":"EF Core first."}` + "\n```", 0, 0, nil
		case questionsSystem:
			var qs []string
			for i := 0; i < 10; i++ {
				n++
				if i < 6 {
					qs = append(qs, fmt.Sprintf(`{"topic":"EF Core","kind":"mcq","q":"mcq %d","choices":["a","b","c","d"],"answer":"b","explain":"because"}`, n))
				} else if i < 8 {
					qs = append(qs, fmt.Sprintf(`{"topic":"C#","kind":"short","q":"short %d","answer":"a value type","explain":"why"}`, n))
				} else {
					lang := map[int]string{8: "sql", 9: "cobol"}[i] // an unknown language becomes C#
					qs = append(qs, fmt.Sprintf(`{"topic":"C#","kind":"code","lang":"%s","q":"code %d","answer":"return -1;","explain":"why"}`, lang, n))
				}
			}
			qs = append(qs, `{"kind":"mcq","q":"broken","choices":["a","b"],"answer":"E"}`) // dropped: no such choice
			return `{"questions":[` + strings.Join(qs, ",") + `]}`, 0, 0, nil
		case gradeSystem:
			return `{"correct":true,"feedback":"right"}`, 0, 0, nil
		default:
			return "Study EF Core.", 0, 0, nil
		}
	}
}

func TestCoach(t *testing.T) {
	dir := t.TempDir()
	resume := filepath.Join(dir, "resume.json")
	os.WriteFile(resume, []byte(`{"name":"P","contact":["secret@example.com"],"skills":["C#","React"]}`), 0o600)
	var prompts []string
	s := &Service{Dir: filepath.Join(dir, "career"), ResumeFile: resume, Claude: fakeAI(&prompts)}
	mux := http.NewServeMux()
	s.Routes(mux, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{Name: "u", Admin: true})))
		})
	})
	do := func(method, path, body string, out any) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if out != nil {
			json.Unmarshal(w.Body.Bytes(), out)
		}
		return w.Code
	}
	idle := func() {
		for i := 0; i < 200; i++ {
			s.mu.Lock()
			b := s.busy
			s.mu.Unlock()
			if b == "" {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("still busy")
	}

	if c := do("POST", "/api/career/log", `{"text":"Wrote a Dapper repository today"}`, nil); c != 204 {
		t.Fatalf("log: %d", c)
	}
	var v view
	do("GET", "/api/career", "", &v) // the first visit makes the plan and the questions
	idle()
	do("GET", "/api/career", "", &v)
	if v.Error != "" || len(v.Topics) != 2 || v.Topics[1].Level != 3 || len(v.Open) != goal || v.Lacking != "EF Core first." {
		t.Fatalf("view %+v", v)
	}
	if strings.Contains(prompts[0], "secret@example.com") || !strings.Contains(prompts[0], "React") || !strings.Contains(prompts[0], "Dapper repository") {
		t.Fatalf("plan prompt: %s", prompts[0])
	}
	if !strings.Contains(prompts[2], "mcq 1") { // the second batch is told what was already asked
		t.Fatalf("second questions prompt doesn't list the first batch: %s", prompts[2])
	}
	for _, q := range v.Open {
		if q.Answer != "" || q.Explain != "" {
			t.Fatalf("open question leaks its answer: %+v", q)
		}
	}

	if c1, c2 := v.Open[8], v.Open[9]; c1.Kind != "code" || c1.Lang != "sql" || c2.Lang != "csharp" || v.Open[6].Lang != "" {
		t.Fatalf("code questions: %+v %+v", c1, c2)
	}

	var got Question
	letter := func(q Question, text string) string { return string(rune('a' + slices.Index(q.Choices, text))) } // the choices are shuffled
	mcq, short := v.Open[0], v.Open[6]
	right := letter(mcq, "b")
	if c := do("POST", "/api/career/answer", `{"id":"`+mcq.ID+`","given":"`+right+`"}`, &got); c != 200 || !got.Correct || got.Answer != strings.ToUpper(right) || got.Explain == "" {
		t.Fatalf("mcq right: %d %+v", c, got)
	}
	if c := do("POST", "/api/career/answer", `{"id":"`+mcq.ID+`","given":"`+right+`"}`, nil); c != 404 {
		t.Fatalf("answering twice: %d", c)
	}
	wrong := letter(v.Open[1], "a")
	do("POST", "/api/career/answer", `{"id":"`+v.Open[1].ID+`","given":"`+wrong+`"}`, &got)
	if got.Correct {
		t.Fatal("wrong mcq answer marked right")
	}
	if c := do("POST", "/api/career/answer", `{"id":"`+short.ID+`","given":"a struct is a value type"}`, &got); c != 200 || !got.Correct || got.Feedback != "right" {
		t.Fatalf("short: %d %+v", c, got)
	}
	code := v.Open[8]
	if c := do("POST", "/api/career/answer", `{"id":"`+code.ID+`","given":"SELECT 1\nFROM t"}`, &got); c != 200 || !got.Correct || got.Lang != "sql" {
		t.Fatalf("code: %d %+v", c, got)
	}
	if p := prompts[len(prompts)-1]; !strings.Contains(p, "LANGUAGE: sql") {
		t.Fatalf("grading prompt lacks the language: %s", p)
	}
	idle()
	do("GET", "/api/career", "", &v)
	if len(v.Open) != goal || v.Today != 4 || v.Total != 4 || v.Right != 3 || v.Topics[0].Asked != 2 || v.Topics[0].Right != 1 {
		t.Fatalf("after answers: open %d, today %d, total %d, right %d, topics %+v", len(v.Open), v.Today, v.Total, v.Right, v.Topics)
	}
	var hist []Question
	do("GET", "/api/career/history", "", &hist)
	if len(hist) != 4 || hist[0].ID != code.ID || hist[1].ID != short.ID || hist[1].Given == "" {
		t.Fatalf("history %+v", hist)
	}

	var c Chat
	if code := do("POST", "/api/career/ask", `{"q":"what next?"}`, &c); code != 200 || c.A != "Study EF Core." {
		t.Fatalf("ask: %d %+v", code, c)
	}
	if p := prompts[len(prompts)-1]; !strings.Contains(p, "they said: "+wrong) || !strings.Contains(p, "what next?") {
		t.Fatalf("chat prompt lacks the misses or the question: %s", p)
	}
}

func TestStreak(t *testing.T) {
	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.Local)
	var done []Question
	add := func(daysAgo, n int) {
		for i := 0; i < n; i++ {
			done = append(done, Question{At: now.AddDate(0, 0, -daysAgo)})
		}
	}
	add(3, 10)
	add(2, 4) // missed the goal: breaks the streak
	add(1, 10)
	add(0, 3)
	if n := streak(done, now); n != 1 {
		t.Fatalf("goal not met yet today: streak %d, want 1", n)
	}
	add(0, 7)
	if n := streak(done, now); n != 2 {
		t.Fatalf("goal met today: streak %d, want 2", n)
	}
}

func TestMix(t *testing.T) {
	at := map[string]int{}
	for range 200 {
		q := Question{Choices: []string{"a", "b", "c", "d"}, Answer: "B", Explain: "because"}
		mix(&q)
		if q.Choices[q.Answer[0]-'A'] != "b" {
			t.Fatalf("the right answer got lost: %+v", q)
		}
		at[q.Answer]++
	}
	if len(at) != 4 {
		t.Errorf("the right answer only lands on %v", at)
	}
	for _, q := range []Question{
		{Choices: []string{"x", "y", "All of the above"}, Answer: "C"},
		{Choices: []string{"x", "y", "A and B"}, Answer: "C"},
		{Choices: []string{"x", "y", "z"}, Answer: "C", Explain: "Option A is wrong because..."},
	} {
		for range 30 {
			mix(&q)
			if q.Answer != "C" {
				t.Fatalf("shuffled choices that depend on their order: %+v", q)
			}
		}
	}
}
