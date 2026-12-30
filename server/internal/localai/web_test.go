package localai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fakeWeb(t *testing.T) *[]string {
	var got []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tavily" {
			if r.Header.Get("Authorization") != "Bearer good" {
				w.WriteHeader(401)
				return
			}
			var q struct{ Query string }
			_ = json.NewDecoder(r.Body).Decode(&q)
			got = append(got, "tavily "+q.Query)
			fmt.Fprint(w, `{"results":[{"title":"Page","url":"https://a.example/x","content":"The answer is 42."},{"title":"Bad","url":"javascript:alert(1)","content":"no"}]}`)
			return
		}
		if q := r.FormValue("srsearch"); q != "" {
			got = append(got, "wiki "+q)
			fmt.Fprint(w, `{"query":{"search":[{"title":"Blue whale"}]}}`)
			return
		}
		fmt.Fprint(w, `{"query":{"pages":[{"extract":"The blue whale is a marine mammal of the ocean, and very large.\nSomething else that has nothing to do with any question at all here.\nThe weight of the heart of a blue whale is about 180 kg according to one study."}]}}`)
	}))
	t.Cleanup(s.Close)
	a, b := tavilyURL, wikipediaURL
	tavilyURL, wikipediaURL = s.URL+"/tavily", s.URL+"/wiki"
	t.Cleanup(func() { tavilyURL, wikipediaURL = a, b })
	return &got
}

func TestWebSearchWhenUnsure(t *testing.T) {
	const low, high = `{"sure":30,"recent":false,"queries":["whale heart weight"]}`, `{"sure":85,"recent":false,"queries":[]}`
	for _, tc := range []struct {
		name, web     string
		says          []string
		searches, ask int // searches, and how often it was asked for an answer
		sure          int
	}{
		{"sure: no search", "true", []string{high, high}, 0, 1, 85},
		{"unsure: searches first", "true", []string{low, high}, 1, 1, 85},
		{"recent: searches although it is sure", "true", []string{`{"sure":95,"recent":true,"queries":["news"]}`, high}, 1, 1, 85},
		{"unsure only afterwards: searches and answers again", "true", []string{high, low, high}, 1, 2, 85},
		{"still unsure after searching: no endless loop", "true", []string{low, low}, 1, 1, 30},
		{"switched off: never searches", "false", []string{low, low}, 0, 1, 30},
		{"nonsense instead of an opinion", "true", []string{"what?"}, 0, 1, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := fakeWeb(t)
			f := newFake(t, 32768, say("an answer [1]"))
			f.says = tc.says
			p := newPage(t, filepath.Join(t.TempDir(), "chats"), f.URL)
			if c, b := p.do("POST", "/a/run", `{"key":"k","title":"T","by":"pc","web":`+tc.web+`,"msg":{"content":"How heavy is it?"}}`); c != 200 {
				t.Fatal(b)
			}
			m := last(p.finish())
			sure := -1
			if m.Sure != nil {
				sure = *m.Sure
			}
			asks := f.asked()
			if m.Content != "an answer [1]" || m.Error != "" || len(*got) != tc.searches || len(asks) != tc.ask || sure != tc.sure {
				t.Fatalf("%+v sure %d, searched %q, asked %d times", m, sure, *got, len(asks))
			}
			if told := strings.Contains(asks[len(asks)-1], "about 180 kg"); told != (tc.searches > 0) || told != (m.Web != nil) {
				t.Fatalf("results in the question: %v, kept: %+v", told, m.Web)
			}
			if m.Web != nil && (m.Web.Sources[0].URL != "https://en.wikipedia.org/wiki/Blue_whale" || len(m.Web.Queries) == 0) {
				t.Fatalf("%+v", m.Web)
			}
		})
	}
}

func TestWebKey(t *testing.T) {
	got := fakeWeb(t)
	dir := t.TempDir()
	p := newPage(t, filepath.Join(dir, "chats"), "http://127.0.0.1:1")
	do := func(method, body string) (int, string) {
		w := httptest.NewRecorder()
		p.mux.ServeHTTP(w, httptest.NewRequest(method, "/api/localai/web", strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	if c, b := do("PUT", `{"key":"wrong"}`); c != 400 || p.c.webKey() != "" {
		t.Fatal("a key that doesn't work isn't saved", c, b)
	}
	if c, b := do("PUT", `{"key":"good"}`); c != 200 || strings.Contains(b, "good") {
		t.Fatal(c, b)
	}
	if _, b := do("GET", ""); !strings.Contains(b, "true") || strings.Contains(b, "good") {
		t.Fatal(b)
	}
	l, err := p.c.lookUp(t.Context(), []string{"q1", "q2", "q3"})
	if err != nil || len(l.Sources) != 1 || l.Sources[0].URL != "https://a.example/x" || !slices.Contains(*got, "tavily q2") || slices.Contains(*got, "tavily q3") {
		t.Fatalf("%+v %v %q", l, err, *got)
	}
	if c, _ := do("PUT", `{"key":""}`); c != 200 {
		t.Fatal(c)
	}
	if _, err := os.Stat(filepath.Join(dir, "web.key")); err == nil {
		t.Fatal("key still there")
	}
}
