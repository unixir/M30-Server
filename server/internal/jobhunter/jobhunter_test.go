package jobhunter

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"m30cloud/internal/auth"
)

func setup(t *testing.T) (*Service, http.Handler, string) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"intervalHours":3,"scoreModel":"haiku","maxScoredPerRun":40}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "status.json"), []byte(`{"lastSummary":"ok"}`), 0o644)
	s := &Service{Dir: dir}
	mux := http.NewServeMux()
	s.Routes(mux, func(h http.Handler) http.Handler { // stand-in for Require: the user comes from a header
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := &auth.User{ID: 1, Name: "x", Admin: r.Header.Get("X-Admin") == "1"}
			h.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
		})
	})
	return s, mux, dir
}

func do(h http.Handler, admin bool, method, url, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	if admin {
		r.Header.Set("X-Admin", "1")
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, r)
	return rr
}

const good = `{"intervalHours":6,"minMatch":75,"paused":false,"excludeContract":true,"titles":["Senior .NET"," "],"locations":["Remote","Pune"]}`

func TestAdminOnly(t *testing.T) {
	_, h, _ := setup(t)
	for _, c := range [][2]string{{"GET", "/api/jobhunter"}, {"PUT", "/api/jobhunter/config"}, {"POST", "/api/jobhunter/run"}} {
		if rr := do(h, false, c[0], c[1], good); rr.Code != 403 {
			t.Errorf("non-admin %s %s: %d", c[0], c[1], rr.Code)
		}
	}
}

func TestChangeFrequencyKeepsOtherSettings(t *testing.T) {
	_, h, dir := setup(t)
	if rr := do(h, true, "PUT", "/api/jobhunter/config", good); rr.Code != 204 {
		t.Fatalf("put: %d %s", rr.Code, rr.Body)
	}
	var m map[string]any
	b, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	_ = json.Unmarshal(b, &m)
	if m["intervalHours"] != float64(6) || m["minMatch"] != float64(75) || m["scoreModel"] != "haiku" || m["maxScoredPerRun"] != float64(40) {
		t.Fatalf("config after save: %v", m)
	}
	if got := m["titles"].([]any); len(got) != 1 {
		t.Fatalf("blank title kept: %v", got)
	}
	rr := do(h, true, "GET", "/api/jobhunter", "")
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"lastSummary":"ok"`) || !strings.Contains(rr.Body.String(), `"intervalHours":6`) {
		t.Fatalf("get: %s", rr.Body)
	}
}

func TestValidationAndRunNow(t *testing.T) {
	_, h, dir := setup(t)
	for name, body := range map[string]string{
		"zero hours":  strings.Replace(good, `"intervalHours":6`, `"intervalHours":0`, 1),
		"too many":    strings.Replace(good, `"intervalHours":6`, `"intervalHours":99`, 1),
		"bad match":   strings.Replace(good, `"minMatch":75`, `"minMatch":0`, 1),
		"no location": strings.Replace(good, `"locations":["Remote","Pune"]`, `"locations":[]`, 1),
	} {
		if rr := do(h, true, "PUT", "/api/jobhunter/config", body); rr.Code != 400 {
			t.Errorf("%s accepted: %d", name, rr.Code)
		}
	}
	if rr := do(h, true, "POST", "/api/jobhunter/run", ""); rr.Code != 202 {
		t.Fatalf("run: %d", rr.Code)
	}
	if _, err := os.Stat(filepath.Join(dir, "run-now")); err != nil {
		t.Fatal("run-now trigger not created")
	}
}

func TestMailsNewestFirstAdminOnly(t *testing.T) {
	_, h, dir := setup(t)
	_ = os.WriteFile(filepath.Join(dir, "mails.json"), []byte(`[{"subject":"first"},{"subject":"second"}]`), 0o644)
	if rr := do(h, false, "GET", "/api/jobhunter/mails", ""); rr.Code != 403 {
		t.Fatalf("non-admin: %d", rr.Code)
	}
	rr := do(h, true, "GET", "/api/jobhunter/mails", "")
	if rr.Code != 200 || strings.Index(rr.Body.String(), "second") > strings.Index(rr.Body.String(), "first") {
		t.Fatalf("order: %s", rr.Body)
	}
	_ = os.Remove(filepath.Join(dir, "mails.json"))
	if rr := do(h, true, "GET", "/api/jobhunter/mails", ""); strings.TrimSpace(rr.Body.String()) != "[]" {
		t.Fatalf("empty log: %s", rr.Body)
	}
}

func TestJobsListOnlyWorthwhile(t *testing.T) {
	_, h, dir := setup(t)
	_ = os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"Jobs":{
	 "a":{"ID":"a","Title":"low55","Status":"low","Match":55,"Priority":55},
	 "b":{"ID":"b","Title":"ready80","Status":"ready","Match":80,"Priority":80,"URL":"https://x.example/b"},
	 "c":{"ID":"c","Title":"rejected","Status":"rejected","Match":90,"Priority":90},
	 "d":{"ID":"d","Title":"low30","Status":"low","Match":30,"Priority":30},
	 "e":{"ID":"e","Title":"skipped","Status":"skipped"},
	 "f":{"ID":"f","Title":"ready95","Status":"ready","Match":95,"Priority":120}}}`), 0o644)
	if rr := do(h, false, "GET", "/api/jobhunter/jobs", ""); rr.Code != 403 {
		t.Fatalf("non-admin: %d", rr.Code)
	}
	rr := do(h, true, "GET", "/api/jobhunter/jobs", "")
	var got []jobView
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if len(got) != 3 || got[0].Title != "ready95" || got[1].Title != "ready80" || got[2].Title != "low55" || got[1].URL != "https://x.example/b" {
		t.Fatalf("jobs = %+v", got)
	}
}

func TestDisabledWithoutDir(t *testing.T) {
	mux := http.NewServeMux()
	(&Service{}).Routes(mux, func(h http.Handler) http.Handler { return h })
	if rr := do(mux, true, "GET", "/api/jobhunter", ""); rr.Code != 404 {
		t.Fatalf("feature should be off: %d", rr.Code)
	}
}

func TestSkipBoards(t *testing.T) {
	_, h, dir := setup(t)
	body := strings.Replace(good, `"titles"`, `"skipSources":["hn","remoteok","linkedin","hn"],"titles"`, 1)
	if rr := do(h, true, "PUT", "/api/jobhunter/config", body); rr.Code != 204 {
		t.Fatalf("put: %d %s", rr.Code, rr.Body)
	}
	var m map[string]any
	b, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	_ = json.Unmarshal(b, &m)
	if got := fmt.Sprint(m["skipSources"]); got != "[hn remoteok]" { // unknown names and repeats dropped
		t.Fatalf("skipSources %s", got)
	}
	all := strings.Replace(good, `"titles"`, `"skipSources":["remotive","remoteok","himalayas","weworkremotely","arbeitnow","hn","adzuna","jooble"],"titles"`, 1)
	if rr := do(h, true, "PUT", "/api/jobhunter/config", all); rr.Code != 400 {
		t.Fatalf("all boards off: %d", rr.Code)
	}
}

func TestMakeRequestShowsPending(t *testing.T) {
	_, h, dir := setup(t)
	_ = os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"Jobs":{
	 "m:1":{"ID":"m:1","Status":"match","Match":80,"Priority":80},
	 "l:1":{"ID":"l:1","Status":"low","Match":60,"Priority":60}}}`), 0o644)
	if rr := do(h, false, "POST", "/api/jobhunter/make", `{"id":"m:1","kind":"resume"}`); rr.Code != 403 {
		t.Fatalf("non-admin: %d", rr.Code)
	}
	for _, bad := range []string{`{"id":"m:1","kind":"essay"}`, `{"id":"l:1","kind":"cover"}`, `{"id":"nope","kind":"cover"}`} {
		if rr := do(h, true, "POST", "/api/jobhunter/make", bad); rr.Code != 400 {
			t.Fatalf("%s: %d", bad, rr.Code)
		}
	}
	if rr := do(h, true, "POST", "/api/jobhunter/make", `{"id":"m:1","kind":"cover"}`); rr.Code != 202 {
		t.Fatalf("make: %d %s", rr.Code, rr.Body)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "requests", "cover-*.json"))
	if len(files) != 1 {
		t.Fatalf("request files: %v", files)
	}
	if b, _ := os.ReadFile(files[0]); string(b) != `{"id":"m:1","kind":"cover"}` {
		t.Fatalf("request body: %s", b)
	}
	var got []jobView
	_ = json.Unmarshal(do(h, true, "GET", "/api/jobhunter/jobs", "").Body.Bytes(), &got)
	if len(got) != 2 || got[0].ID != "m:1" || fmt.Sprint(got[0].Pending) != "[cover]" {
		t.Fatalf("jobs = %+v", got)
	}
}

func TestBoardKeysKeepOtherLines(t *testing.T) {
	_, h, dir := setup(t)
	env := filepath.Join(dir, ".env")
	_ = os.WriteFile(env, []byte("# comment\nCLAUDE_CODE_OAUTH_TOKEN=secret-token\nJOOBLE_KEY=old\n"), 0o600)
	if rr := do(h, false, "PUT", "/api/jobhunter/keys", `{"JOOBLE_KEY":"x"}`); rr.Code != 403 {
		t.Fatalf("non-admin: %d", rr.Code)
	}
	for _, bad := range []string{`{"CLAUDE_CODE_OAUTH_TOKEN":"x"}`, `{"JOOBLE_KEY":"a b"}`, `{"JOOBLE_KEY":"a\nMAIL_TO=x"}`} {
		if rr := do(h, true, "PUT", "/api/jobhunter/keys", bad); rr.Code != 400 {
			t.Fatalf("%s: %d", bad, rr.Code)
		}
	}
	if rr := do(h, true, "PUT", "/api/jobhunter/keys", `{"JOOBLE_KEY":"new-key-1","ADZUNA_APP_ID":"abc123"}`); rr.Code != 200 {
		t.Fatalf("put: %d %s", rr.Code, rr.Body)
	}
	b, _ := os.ReadFile(env)
	if string(b) != "# comment\nCLAUDE_CODE_OAUTH_TOKEN=secret-token\nJOOBLE_KEY=new-key-1\nADZUNA_APP_ID=abc123\n" {
		t.Fatalf(".env = %q", b)
	}
	rr := do(h, true, "GET", "/api/jobhunter", "")
	if strings.Contains(rr.Body.String(), "new-key-1") || strings.Contains(rr.Body.String(), "secret-token") {
		t.Fatal("a key value leaked into GET")
	}
	var got struct{ Keys map[string]bool }
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if !got.Keys["JOOBLE_KEY"] || !got.Keys["ADZUNA_APP_ID"] || got.Keys["ADZUNA_APP_KEY"] {
		t.Fatalf("keys = %v", got.Keys)
	}
	_ = do(h, true, "PUT", "/api/jobhunter/keys", `{"JOOBLE_KEY":""}`) // clearing
	if b, _ := os.ReadFile(env); !strings.Contains(string(b), "\nJOOBLE_KEY=\n") {
		t.Fatalf("clear: %q", b)
	}
}

func TestUS1OnlyWhileUp(t *testing.T) {
	s, h, dir := setup(t)
	body := `{"intervalHours":3,"minMatch":70,"titles":["Dev"],"locations":["Pune"],"ai":"us-1"}`
	s.US1 = "http://127.0.0.1:1" // nothing listens: PC off
	if rr := do(h, true, "PUT", "/api/jobhunter/config", body); rr.Code != 409 {
		t.Fatalf("offline: want 409, got %d", rr.Code)
	}
	pc := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer pc.Close()
	s.US1 = pc.URL
	if rr := do(h, true, "PUT", "/api/jobhunter/config", body); rr.Code != 204 {
		t.Fatalf("online: want 204, got %d %s", rr.Code, rr.Body)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "config.json")); !strings.Contains(string(b), `"ai": "us-1"`) {
		t.Fatalf("config.json: %s", b)
	}
	if rr := do(h, true, "PUT", "/api/jobhunter/config", strings.Replace(body, "us-1", "gpt", 1)); rr.Code != 400 {
		t.Fatalf("unknown ai: want 400, got %d", rr.Code)
	}
}

func TestAddJobByLink(t *testing.T) {
	_, h, dir := setup(t)
	if rr := do(h, false, "POST", "/api/jobhunter/add", `{"url":"https://indeed.com/viewjob?jk=1"}`); rr.Code != 403 {
		t.Fatalf("non-admin: %d", rr.Code)
	}
	for _, bad := range []string{`{"url":"indeed.com/x"}`, `{"url":"javascript:alert(1)"}`, `{"url":"file:///etc/passwd"}`, `{"url":"https://x.io","title":"` + strings.Repeat("t", 201) + `"}`} {
		if rr := do(h, true, "POST", "/api/jobhunter/add", bad); rr.Code != 400 {
			t.Fatalf("%s: %d", bad, rr.Code)
		}
	}
	rr := do(h, true, "POST", "/api/jobhunter/add", `{"url":" https://indeed.com/viewjob?jk=1 ","text":"  We need a .NET dev  "}`)
	if rr.Code != 202 {
		t.Fatalf("add: %d %s", rr.Code, rr.Body)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "requests", "add-*.json"))
	b, _ := os.ReadFile(files[0])
	var q addReq
	_ = json.Unmarshal(b, &q)
	if len(files) != 1 || q.Kind != "add" || q.URL != "https://indeed.com/viewjob?jk=1" || q.Text != "We need a .NET dev" || q.ID != manualID(q.URL) {
		t.Fatalf("request %v: %s", files, b)
	}
	var got []jobView // shown at once, before the daemon has read it, ahead of other jobs
	_ = os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"Jobs":{"m:1":{"ID":"m:1","Status":"match","Match":90,"Priority":90}}}`), 0o644)
	_ = json.Unmarshal(do(h, true, "GET", "/api/jobhunter/jobs", "").Body.Bytes(), &got)
	if len(got) != 2 || got[0].Status != "adding" || got[0].Title != q.URL || got[0].Source != "Added by you" {
		t.Fatalf("jobs = %+v", got)
	}
	// Once the daemon has it, it's listed once; one it couldn't read asks for the description.
	_ = os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"Jobs":{"`+q.ID+`":{"ID":"`+q.ID+`","Status":"needtext","MakeErr":"paste it"}}}`), 0o644)
	got = nil
	_ = json.Unmarshal(do(h, true, "GET", "/api/jobhunter/jobs", "").Body.Bytes(), &got)
	if len(got) != 1 || got[0].Status != "needtext" || fmt.Sprint(got[0].Pending) != "[add]" {
		t.Fatalf("jobs = %+v", got)
	}
}

func TestStage(t *testing.T) {
	_, h, dir := setup(t)
	_ = os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"Jobs":{"m:1":{"ID":"m:1","Status":"match","Match":90}}}`), 0o644)
	if rr := do(h, false, "PUT", "/api/jobhunter/stage", `{"IDs":["m:1"],"Stage":"applied"}`); rr.Code != 403 {
		t.Fatalf("non-admin: %d", rr.Code)
	}
	if rr := do(h, true, "PUT", "/api/jobhunter/stage", `{"IDs":["m:1"],"Stage":"hired!"}`); rr.Code != 400 {
		t.Fatalf("bad stage: %d", rr.Code)
	}
	if rr := do(h, true, "PUT", "/api/jobhunter/stage", `{"IDs":["nope"],"Stage":"applied"}`); rr.Code != 404 {
		t.Fatalf("unknown job: %d", rr.Code)
	}
	list := func() jobView {
		var got []jobView
		_ = json.Unmarshal(do(h, true, "GET", "/api/jobhunter/jobs", "").Body.Bytes(), &got)
		return got[0]
	}
	if rr := do(h, true, "PUT", "/api/jobhunter/stage", `{"IDs":["m:1"],"Stage":"interview"}`); rr.Code != 204 {
		t.Fatalf("set: %d %s", rr.Code, rr.Body)
	}
	if j := list(); j.Stage != "interview" || j.StageAt.IsZero() {
		t.Fatalf("after set: %+v", j)
	}
	do(h, true, "PUT", "/api/jobhunter/stage", `{"IDs":["m:1"],"Stage":""}`)
	if j := list(); j.Stage != "" {
		t.Fatalf("after clear: %+v", j)
	}
	// Stash keeps the status and survives a status change; restoring an untouched job leaves no entry.
	do(h, true, "PUT", "/api/jobhunter/stage", `{"IDs":["m:1"],"Stage":"skipped"}`)
	if rr := do(h, true, "PUT", "/api/jobhunter/stage", `{"IDs":["m:1"],"Stashed":true}`); rr.Code != 204 {
		t.Fatalf("stash: %d", rr.Code)
	}
	if j := list(); !j.Stashed || j.Stage != "skipped" {
		t.Fatalf("after stash: %+v", j)
	}
	do(h, true, "PUT", "/api/jobhunter/stage", `{"IDs":["m:1"],"Stage":""}`)
	if j := list(); !j.Stashed {
		t.Fatalf("status change unstashed it: %+v", j)
	}
	do(h, true, "PUT", "/api/jobhunter/stage", `{"IDs":["m:1"],"Stashed":false}`)
	if b, _ := os.ReadFile(filepath.Join(dir, "stages.json")); string(b) != "{}" {
		t.Fatalf("stages.json = %s", b)
	}
	if rr := do(h, true, "PUT", "/api/jobhunter/stage", `{"IDs":[],"Stashed":true}`); rr.Code != 400 {
		t.Fatalf("no ids: %d", rr.Code)
	}
}
