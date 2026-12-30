package photos

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"m30cloud/internal/auth"
)

func (g *gallery) ok(user, method, url, body string) string {
	g.t.Helper()
	code, b := g.do(user, method, url, body)
	if code != 200 && code != 204 {
		g.t.Fatal(method, url, code, b)
	}
	return b
}

func (g *gallery) box(user, box string) []int64 {
	g.t.Helper()
	var v struct{ Photos []struct{ ID int64 } }
	if err := json.Unmarshal([]byte(g.ok(user, "GET", "/api/photos/"+box, "")), &v); err != nil {
		g.t.Fatal(err)
	}
	var ids []int64
	for _, p := range v.Photos {
		ids = append(ids, p.ID)
	}
	return ids
}

func (g *gallery) timeline(user string) int {
	g.t.Helper()
	var v struct{ Total int }
	_ = json.Unmarshal([]byte(g.ok(user, "GET", "/api/photos", "")), &v)
	return v.Total
}

func ids(l ...int64) string { b, _ := json.Marshal(map[string]any{"ids": l}); return string(b) }

func (g *gallery) read(user, rel string) string {
	b, _ := os.ReadFile(g.file(user, rel))
	return string(b)
}

func TestDeleteAndRestore(t *testing.T) {
	g := newGallery(t)
	a := g.put("ann", "a.jpg", "one")
	g.put("ann", "copy/a.jpg", "one")
	b := g.put("bob", "b.jpg", "two")
	c := g.cNew("ann", fmt.Sprintf(`{"name":"x","ids":[%d]}`, a))
	g.ok("ann", "POST", "/api/photos/delete", ids(a, b))
	if g.timeline("ann") != 0 || g.timeline("bob") != 1 || exists(g.file("ann", "a.jpg")) || exists(g.file("ann", "copy/a.jpg")) || !exists(g.file("bob", "b.jpg")) {
		t.Fatal("ann's two copies must go, bob's photo must stay")
	}
	if code, _ := g.do("ann", "GET", fmt.Sprintf("/api/photos/%d/view", a), ""); code != 404 {
		t.Fatal(code)
	}
	box := g.box("ann", "deleted")
	if len(box) != 1 || len(g.box("bob", "deleted")) != 0 {
		t.Fatal(box)
	}
	view := fmt.Sprintf("/api/photos/deleted/%d/view", box[0])
	if body := g.ok("ann", "GET", view, ""); body != "one" {
		t.Fatal(body)
	}
	g.cWant(404, "bob", "GET", view, "")
	g.ok("bob", "POST", "/api/photos/deleted/purge", ids(box...))
	g.ok("bob", "POST", "/api/photos/deleted/restore", ids(box...))
	if err := os.WriteFile(g.file("ann", "a.jpg"), []byte("another"), 0o644); err != nil { // the old name is taken now
		t.Fatal(err)
	}
	g.ok("ann", "POST", "/api/photos/deleted/restore", ids(box...))
	if g.read("ann", "a.jpg") != "another" || g.read("ann", "a (2).jpg") != "one" || g.read("ann", "copy/a.jpg") != "one" {
		t.Fatal("a restore must never overwrite or lose a file")
	}
	g.ScanAll()
	if g.timeline("ann") != 2 || len(g.box("ann", "deleted")) != 0 || g.cList("ann")[0].ID != c || g.cList("ann")[0].Count != 1 {
		t.Fatal(g.timeline("ann"), g.cList("ann"))
	}
}

func TestPurgeAndOldOnes(t *testing.T) {
	g := newGallery(t)
	a, b := g.put("ann", "a.jpg", "one"), g.put("ann", "b.jpg", "two")
	g.ok("ann", "POST", "/api/photos/delete", ids(a, b))
	files := func() int {
		l, _ := filepath.Glob(filepath.Join(g.Data, "photos-vault", "1", "deleted", "*"))
		return len(l)
	}
	box := g.box("ann", "deleted")
	g.ok("ann", "POST", "/api/photos/deleted/purge", ids(box[0]))
	if files() != 1 || len(g.box("ann", "deleted")) != 1 {
		t.Fatal(files())
	}
	now := time.Now()
	g.emptyOld(now.Add(40 * 24 * time.Hour)) // the clock says 40 days later...
	g.emptied, g.started = time.Time{}, now.Add(40*24*time.Hour)
	if files() != 0 {
		t.Fatal("30 days are over")
	}
	c := g.put("ann", "c.jpg", "three")
	g.ok("ann", "POST", "/api/photos/delete", ids(c))
	g.emptyOld(now.Add(40*24*time.Hour + time.Minute)) // ...but the server has just started
	if files() != 1 {
		t.Fatal("nothing may be deleted in the first hour")
	}
	g.started = now.Add(-2 * time.Hour)
	g.emptyOld(now.Add(29 * 24 * time.Hour))
	if files() != 1 {
		t.Fatal("29 days are too early")
	}
	g.put("ann", "c.jpg", "three") // uploaded again: shows up again
	if g.timeline("ann") != 1 {
		t.Fatal("a photo uploaded again must show")
	}
}

func TestVaultAfterPowerCut(t *testing.T) {
	for _, c := range []struct {
		name, state  string
		orig, vault  bool // which files are there
		wantTimeline int
		wantDeleted  int
	}{
		{"in, not moved yet", "in", true, false, 0, 1},
		{"in, already moved", "in", false, true, 0, 1},
		{"out, not moved yet", "out", false, true, 1, 0},
		{"out, already moved", "out", true, false, 1, 0},
		{"out, another file has the name", "out", true, true, 2, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := newGallery(t)
			a := g.put("ann", "a.jpg", "one")
			g.ok("ann", "POST", "/api/photos/delete", ids(a))
			v, err := g.vaultRows("")
			if err != nil || len(v) != 1 {
				t.Fatal(v, err)
			}
			src, dst := g.vaultPath(v[0]), g.file("ann", "a.jpg")
			switch {
			case c.orig && c.vault:
				_ = os.WriteFile(dst, []byte("another"), 0o644)
			case c.orig:
				_ = os.Rename(src, dst)
			}
			_, _ = g.DB.Exec(`UPDATE photo_vault SET state=?`, c.state)
			g.recoverVault()
			g.ScanAll()
			if n, d := g.timeline("ann"), len(g.box("ann", "deleted")); n != c.wantTimeline || d != c.wantDeleted {
				t.Fatal("timeline", n, "deleted", d)
			}
			if c.wantDeleted == 1 && !exists(src) || c.wantTimeline == 1 && g.read("ann", "a.jpg") != "one" || c.wantTimeline == 2 && g.read("ann", "a (2).jpg") != "one" {
				t.Fatal("the photo is lost")
			}
		})
	}
}

// open unlocks the hidden folder and returns a request function that keeps the cookie.
func (g *gallery) open(user, url, body string) (int, func(method, url, body string) (int, string)) {
	send := func(cookie, method, url, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		w := httptest.NewRecorder()
		u := &auth.User{ID: map[string]int64{"ann": 1, "bob": 2}[user], Name: user}
		g.mux.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
		return w
	}
	w := send("", "POST", url, body)
	cookie, _, _ := strings.Cut(w.Header().Get("Set-Cookie"), ";")
	return w.Code, func(method, url, body string) (int, string) {
		w := send(cookie, method, url, body)
		if w.Header().Get("Cache-Control") != "no-store" {
			g.t.Error(url, "must not be kept by the browser")
		}
		return w.Code, w.Body.String()
	}
}

func TestHidden(t *testing.T) {
	g := newGallery(t)
	g.CheckPassword = func(name, p string) bool { return p == name+"-account" }
	a := g.put("ann", "a.jpg", "one")
	g.cWant(409, "ann", "POST", "/api/photos/hide", ids(a)) // no password yet
	const set, unlock = "/api/photos/hidden/password", "/api/photos/hidden/unlock"
	g.cWant(400, "ann", "POST", set, `{"password":"short"}`)
	code, ann := g.open("ann", set, `{"password":"secret1"}`) // the first one needs no other password
	if code != 204 {
		t.Fatal(code)
	}
	g.ok("ann", "POST", "/api/photos/hide", ids(a))
	if g.timeline("ann") != 0 || exists(g.file("ann", "a.jpg")) {
		t.Fatal("still there")
	}
	if h, _ := filepath.Glob(filepath.Join(g.Data, "users", "ann", "*", "*")); len(h) != 0 {
		t.Fatal("Drive and WebDAV would show", h)
	}
	g.put2("ann", "again.jpg", "one") // the backup app sends it again
	if g.timeline("ann") != 0 || exists(g.file("ann", "again.jpg")) {
		t.Fatal("must be hidden again")
	}
	_, body := ann("GET", "/api/photos/hidden", "")
	var v struct{ Photos []struct{ ID int64 } }
	if json.Unmarshal([]byte(body), &v); len(v.Photos) != 1 {
		t.Fatal(body)
	}
	view := fmt.Sprintf("/api/photos/hidden/%d/view", v.Photos[0].ID)
	if code, body := ann("GET", view, ""); code != 200 || body != "one" {
		t.Fatal(code, body)
	}
	// Without the cookie, as somebody else, or through "deleted": nothing.
	for _, u := range []string{"/api/photos/hidden", view} {
		g.cWant(423, "ann", "GET", u, "")
	}
	g.cWant(423, "ann", "POST", "/api/photos/hidden/restore", ids(v.Photos[0].ID))
	g.cWant(404, "ann", "GET", strings.Replace(view, "hidden", "deleted", 1), "")
	g.ok("ann", "POST", "/api/photos/deleted/purge", ids(v.Photos[0].ID))
	_, bob := g.open("bob", set, `{"account":"bob-account","password":"secret2"}`)
	if code, _ := bob("GET", view, ""); code != 404 {
		t.Fatal(code)
	}
	// Five idle minutes, or "lock", close it.
	for k, o := range g.unlocks.open {
		o.last = o.last.Add(-hiddenIdle - time.Second)
		g.unlocks.open[k] = o
	}
	if code, _ := ann("GET", view, ""); code != 423 {
		t.Fatal(code)
	}
	code, ann = g.open("ann", unlock, `{"password":"secret1"}`)
	if c, _ := ann("GET", view, ""); code != 204 || c != 200 {
		t.Fatal(code, c)
	}
	g.ok("ann", "POST", "/api/photos/hidden/lock", "")
	if code, _ := ann("GET", view, ""); code != 423 {
		t.Fatal(code)
	}
	_, ann = g.open("ann", unlock, `{"password":"secret1"}`)
	if code, b := ann("POST", "/api/photos/hidden/restore", ids(v.Photos[0].ID)); code != 204 {
		t.Fatal(code, b)
	}
	g.ScanAll()
	if g.timeline("ann") != 1 || g.read("ann", "a.jpg") != "one" || g.read("ann", "again.jpg") != "one" {
		t.Fatal("both copies must be back")
	}
}

// put2 writes a file that the scan is expected to take away.
func (g *gallery) put2(user, rel, content string) {
	_ = os.WriteFile(g.file(user, rel), []byte(content), 0o644)
	g.ScanAll()
}

func TestHiddenTries(t *testing.T) {
	g := newGallery(t)
	g.CheckPassword = func(_, p string) bool { return p == "account" }
	const set, unlock = "/api/photos/hidden/password", "/api/photos/hidden/unlock"
	g.ok("ann", "POST", set, `{"password":"secret0"}`)
	g.cWant(403, "ann", "POST", set, `{"password":"secret1"}`) // a second one does
	g.cWant(403, "ann", "POST", unlock, `{"password":"secret1"}`)
	g.ok("ann", "POST", set, `{"account":"account","password":"secret1"}`)
	for i := range 5 {
		if i%2 == 0 {
			g.cWant(403, "ann", "POST", unlock, `{"password":"wrong"}`)
		} else {
			g.cWant(403, "ann", "POST", set, `{"account":"wrong","password":"secret9"}`) // counts too
		}
	}
	g.cWant(429, "ann", "POST", unlock, `{"password":"secret1"}`)
	g.cWant(429, "ann", "POST", set, `{"account":"account","password":"secret9"}`)
	g.cWant(409, "bob", "POST", unlock, `{"password":"secret1"}`) // not locked, just not set
	_, _ = g.DB.Exec(`UPDATE hidden_auth SET until=1`)            // 15 minutes later
	g.cWant(403, "ann", "POST", unlock, `{"password":"wrong"}`)
	g.cWant(204, "ann", "POST", unlock, `{"password":"secret1"}`)
}
