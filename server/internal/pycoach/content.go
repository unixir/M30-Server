package pycoach

import (
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

//go:embed content/*.md
var contentFS embed.FS

// Track groups topics in the sidebar, in this order.
type Track struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Blurb string `json:"blurb"`
}

var Tracks = []Track{
	{"core", "Python core", "The language, quickly, with the C# comparison where Python really differs."},
	{"work", "Python for real work", "Environments, files, data formats, tests, databases, concurrency."},
	{"services", "Services and data", "HTTP clients, retries, pydantic, FastAPI, webhooks, auth, SQL, pandas, deployment."},
	{"llm", "LLM engineering", "Calling models, prompts, structured output, tool use, streaming, RAG, evals and guardrails."},
}

// Area is one of the knowledge scores on the dashboard.
type Area struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

var Areas = []Area{
	{"language", "Core language"},
	{"idioms", "Pythonic idioms"},
	{"tooling", "Tooling and testing"},
	{"data", "Files and data"},
	{"concurrency", "Concurrency"},
	{"apis", "Services and APIs"},
	{"llm", "LLM engineering"},
}

// Question kinds: mcq and output are marked by comparing, code by running the answer with Tests.
type Question struct {
	ID      string
	Kind    string // "mcq", "output" or "code"
	Q       string // markdown, may hold code fences
	Choices []string
	Answer  string // mcq: the right choice's letter; output: the exact expected output
	Tests   string // code: appended to the answer and run; passing = exit 0
	Model   string // code: a model answer, shown afterwards
	Explain string
}

type Topic struct {
	ID      string
	Track   string
	Title   string
	Area    string
	Minutes int
	Lesson  string // markdown
	Quiz    []Question
}

var (
	topics []*Topic
	byID   = map[string]*Topic{}
)

func init() {
	var err error
	if topics, err = loadAll(contentFS); err != nil {
		panic("pycoach content: " + err.Error())
	}
	for _, t := range topics {
		byID[t.ID] = t
	}
}

func loadAll(fsys fs.FS) ([]*Topic, error) {
	files, err := fs.Glob(fsys, "content/*.md")
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []*Topic
	seen := map[string]bool{}
	for _, f := range files {
		b, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		t, err := parseTopic(string(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if seen[t.ID] {
			return nil, fmt.Errorf("%s: duplicate id %q", f, t.ID)
		}
		seen[t.ID] = true
		out = append(out, t)
	}
	// topics are listed track by track, in file order inside each track
	rank := map[string]int{}
	for i, tr := range Tracks {
		rank[tr.Key] = i
	}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Track] < rank[out[j].Track] })
	return out, nil
}

// parseTopic reads one content file: front matter, the lesson, then "## Quiz" with "### mcq|output|code" questions.
func parseTopic(src string) (*Topic, error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	rest, ok := strings.CutPrefix(src, "---\n")
	if !ok {
		return nil, fmt.Errorf("no front matter")
	}
	head, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return nil, fmt.Errorf("front matter isn't closed")
	}
	t := &Topic{Minutes: 5}
	for _, l := range strings.Split(head, "\n") {
		k, v, _ := strings.Cut(l, ":")
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "id":
			t.ID = v
		case "track":
			t.Track = v
		case "title":
			t.Title = v
		case "area":
			t.Area = v
		case "minutes":
			fmt.Sscan(v, &t.Minutes)
		}
	}
	if t.ID == "" || t.Title == "" {
		return nil, fmt.Errorf("id and title are required")
	}
	if !validTrack(t.Track) {
		return nil, fmt.Errorf("unknown track %q", t.Track)
	}
	if !validArea(t.Area) {
		return nil, fmt.Errorf("unknown area %q", t.Area)
	}
	lines := strings.Split(body, "\n")
	fence := false
	quiz := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "```") {
			fence = !fence
		}
		if !fence && l == "## Quiz" {
			quiz = i
			break
		}
	}
	if quiz < 0 {
		return nil, fmt.Errorf("no \"## Quiz\" section")
	}
	t.Lesson = strings.TrimSpace(strings.Join(lines[:quiz], "\n"))
	var err error
	if t.Quiz, err = parseQuiz(t.ID, lines[quiz+1:]); err != nil {
		return nil, err
	}
	if len(t.Quiz) < 3 {
		return nil, fmt.Errorf("a topic needs at least 3 questions")
	}
	return t, nil
}

func validTrack(k string) bool {
	for _, t := range Tracks {
		if t.Key == k {
			return true
		}
	}
	return false
}

func validArea(k string) bool {
	for _, a := range Areas {
		if a.Key == k {
			return true
		}
	}
	return false
}

func parseQuiz(topic string, lines []string) ([]Question, error) {
	var blocks [][]string
	var kinds []string
	fence := false
	for _, l := range lines {
		if strings.HasPrefix(l, "```") {
			fence = !fence
		}
		if !fence && strings.HasPrefix(l, "### ") {
			kinds = append(kinds, strings.TrimSpace(l[4:]))
			blocks = append(blocks, nil)
			continue
		}
		if len(blocks) > 0 {
			blocks[len(blocks)-1] = append(blocks[len(blocks)-1], l)
		}
	}
	var out []Question
	for n, b := range blocks {
		q := Question{ID: fmt.Sprintf("%s-%d", topic, n+1), Kind: kinds[n]}
		var text, explain []string
		var want []string
		fence, info := false, ""
		var code []string
		for _, l := range b {
			if strings.HasPrefix(l, "```") {
				if !fence {
					fence, info, code = true, strings.TrimSpace(strings.TrimPrefix(l, "```")), nil
					if info != "python test" && info != "python model" {
						text = append(text, l)
					}
				} else {
					fence = false
					switch info {
					case "python test":
						q.Tests = strings.Join(code, "\n")
					case "python model":
						q.Model = strings.Join(code, "\n")
					default:
						text = append(text, l)
					}
				}
				continue
			}
			if fence {
				if info == "python test" || info == "python model" {
					code = append(code, l)
				} else {
					text = append(text, l)
				}
				continue
			}
			switch {
			case strings.HasPrefix(l, "- [ ] "):
				q.Choices = append(q.Choices, l[6:])
			case strings.HasPrefix(l, "- [x] "):
				q.Answer = string(rune('A' + len(q.Choices)))
				q.Choices = append(q.Choices, l[6:])
			case l == "=" || strings.HasPrefix(l, "= "):
				want = append(want, strings.TrimPrefix(strings.TrimPrefix(l, "="), " "))
			case strings.HasPrefix(l, ">"):
				explain = append(explain, strings.TrimSpace(strings.TrimPrefix(l, ">")))
			default:
				text = append(text, l)
			}
		}
		q.Q = strings.TrimSpace(strings.Join(text, "\n"))
		q.Explain = strings.TrimSpace(strings.Join(explain, " "))
		switch q.Kind {
		case "mcq":
			if len(q.Choices) < 3 || q.Answer == "" {
				return nil, fmt.Errorf("%s: an mcq needs 3+ choices and one [x]", q.ID)
			}
		case "output":
			q.Answer = Normalize(strings.Join(want, "\n"))
			if q.Answer == "" {
				return nil, fmt.Errorf("%s: an output question needs \"= \" lines", q.ID)
			}
		case "code":
			if q.Tests == "" || q.Model == "" {
				return nil, fmt.Errorf("%s: a code question needs a `python test` and a `python model` block", q.ID)
			}
		default:
			return nil, fmt.Errorf("%s: unknown kind %q", q.ID, q.Kind)
		}
		if q.Q == "" {
			return nil, fmt.Errorf("%s: no question text", q.ID)
		}
		out = append(out, q)
	}
	return out, nil
}

// Normalize makes two outputs comparable: no trailing spaces, no blank lines at either end.
func Normalize(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}

// Loose is Normalize that also forgives spacing around punctuation, so {'a':1} matches {'a': 1} and f(1,2) matches
// f(1, 2). Spaces between words stay significant. Used to mark "what does it print" answers.
func Loose(s string) string {
	lines := strings.Split(Normalize(s), "\n")
	for i, l := range lines {
		l = strings.Join(strings.Fields(l), " ")
		for _, p := range []string{",", ":", "{", "}", "[", "]", "(", ")"} {
			l = strings.ReplaceAll(l, " "+p, p)
			l = strings.ReplaceAll(l, p+" ", p)
		}
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}
