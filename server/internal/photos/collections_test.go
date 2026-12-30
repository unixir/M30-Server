package photos

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type cItem struct {
	ID    int64
	Name  string
	Count int
	Cover int64
}

func (g *gallery) cList(user string) (l []cItem) {
	g.t.Helper()
	code, body := g.do(user, "GET", "/api/collections", "")
	if err := json.Unmarshal([]byte(body), &l); code != 200 || err != nil {
		g.t.Fatal(code, body, err)
	}
	return l
}

func (g *gallery) cPhotos(user string, cid int64) (paths string) {
	g.t.Helper()
	var v struct{ Photos []Photo }
	code, body := g.do(user, "GET", fmt.Sprintf("/api/collections/%d/photos", cid), "")
	if err := json.Unmarshal([]byte(body), &v); code != 200 || err != nil {
		g.t.Fatal(code, body, err)
	}
	for _, p := range v.Photos {
		paths += p.Path + " "
	}
	return strings.TrimSpace(paths)
}

func (g *gallery) cNew(user, body string) int64 {
	g.t.Helper()
	var v struct{ ID int64 }
	code, b := g.do(user, "POST", "/api/collections", body)
	if err := json.Unmarshal([]byte(b), &v); code != 200 || err != nil || v.ID == 0 {
		g.t.Fatal(code, b, err)
	}
	return v.ID
}

func (g *gallery) cWant(want int, user, method, url, body string) {
	g.t.Helper()
	if code, b := g.do(user, method, url, body); code != want {
		g.t.Errorf("%s %s %s as %s: %d, want %d: %s", method, url, body[:min(len(body), 60)], user, code, want, b)
	}
}

func TestCollectionsListCountCover(t *testing.T) {
	g := newGallery(t)
	if l := g.cList("ann"); l == nil || len(l) != 0 {
		t.Fatal("no collections must be [], not null")
	}
	a, b := g.put("ann", "a.jpg", "one"), g.put("ann", "b.jpg", "two")
	g.put("ann", "copy/a.jpg", "one")
	_, _ = g.DB.Exec(`UPDATE photos SET taken=id`)
	c1 := g.cNew("ann", fmt.Sprintf(`{"name":" Goa ","ids":[%d,%d]}`, a, b))
	c2 := g.cNew("ann", `{"name":"Empty"}`)
	if l := g.cList("ann"); len(l) != 2 || l[0] != (cItem{c2, "Empty", 0, 0}) || l[1].ID != c1 || l[1].Name != "Goa" || l[1].Count != 2 {
		t.Fatal(l)
	}
	if p := g.cPhotos("ann", c1); p != "b.jpg a.jpg" {
		t.Fatal(p)
	}
	u := fmt.Sprintf("/api/collections/%d", c1)
	g.cWant(204, "ann", "PUT", u, fmt.Sprintf(`{"cover":%d}`, b))
	if l := g.cList("ann"); l[1].Cover != b || l[1].Name != "Goa" {
		t.Fatal(l)
	}
	g.cWant(204, "ann", "POST", u+"/photos", fmt.Sprintf(`{"ids":[%d,%d]}`, a, a))
	g.cWant(204, "ann", "POST", u+"/remove", fmt.Sprintf(`{"ids":[%d]}`, b))
	if l := g.cList("ann"); l[1].Count != 1 || g.cPhotos("ann", c1) != "a.jpg" {
		t.Fatal(l)
	}
	g.cWant(400, "ann", "PUT", u, fmt.Sprintf(`{"cover":%d}`, b))
}

func TestCollectionsPrivate(t *testing.T) {
	g := newGallery(t)
	a, b := g.put("ann", "a.jpg", "one"), g.put("bob", "b.jpg", "two")
	same := g.put("bob", "same.jpg", "one") // the same picture, but bob's own
	ann := g.cNew("ann", fmt.Sprintf(`{"name":"x","ids":[%d]}`, a))
	bob := g.cNew("bob", fmt.Sprintf(`{"name":"y","ids":[%d,%d]}`, a, b))
	if p := g.cPhotos("bob", bob); p != "b.jpg" {
		t.Fatal(p)
	}
	u := fmt.Sprintf("/api/collections/%d", ann)
	for _, x := range [][3]string{{"PUT", u, `{"name":"z"}`}, {"DELETE", u, ""}, {"GET", u + "/photos", ""},
		{"POST", u + "/photos", fmt.Sprintf(`{"ids":[%d]}`, b)}, {"POST", u + "/remove", fmt.Sprintf(`{"ids":[%d,%d]}`, a, same)}} {
		g.cWant(404, "bob", x[0], x[1], x[2])
	}
	g.cWant(400, "bob", "PUT", fmt.Sprintf("/api/collections/%d", bob), fmt.Sprintf(`{"cover":%d}`, a))
	if l := g.cList("ann"); len(l) != 1 || l[0].Name != "x" || g.cPhotos("ann", ann) != "a.jpg" || len(g.cList("bob")) != 1 {
		t.Fatal(l)
	}
}

func TestCollectionsSurvivesMoveAndDelete(t *testing.T) {
	g := newGallery(t)
	a := g.put("ann", "a.jpg", "one")
	c := g.cNew("ann", fmt.Sprintf(`{"name":"x","ids":[%d]}`, a))
	to := g.file("ann", "2026/moved.jpg")
	_ = os.MkdirAll(filepath.Dir(to), 0o755)
	if err := os.Rename(g.file("ann", "a.jpg"), to); err != nil {
		t.Fatal(err)
	}
	g.ScanAll()
	if p := g.cPhotos("ann", c); p != "2026/moved.jpg" || g.cList("ann")[0].Count != 1 {
		t.Fatal(p)
	}
	g.cWant(204, "ann", "DELETE", fmt.Sprintf("/api/collections/%d", c), "")
	if _, err := os.Stat(to); err != nil || len(g.cList("ann")) != 0 {
		t.Fatal(err)
	}
	var left int
	_ = g.DB.QueryRow(`SELECT COUNT(*) FROM collection_photos`).Scan(&left)
	if left != 0 {
		t.Fatal("rows left behind:", left)
	}
}

func TestCollectionsLimits(t *testing.T) {
	g := newGallery(t)
	c := g.cNew("ann", `{"name":"`+strings.Repeat("क", 120)+`"}`) // 120 letters, 360 bytes
	u := fmt.Sprintf("/api/collections/%d", c)
	for _, n := range []string{"", "   ", strings.Repeat("क", 121)} {
		g.cWant(400, "ann", "POST", "/api/collections", `{"name":"`+n+`"}`)
		g.cWant(400, "ann", "PUT", u, `{"name":"`+n+`"}`)
	}
	ids := func(n int) string { return `"ids":[` + strings.TrimSuffix(strings.Repeat("7,", n), ",") + `]` }
	g.cWant(200, "ann", "POST", "/api/collections", `{"name":"ok",`+ids(1000)+`}`)
	g.cWant(400, "ann", "POST", "/api/collections", `{"name":"no",`+ids(1001)+`}`)
	for _, x := range []string{"/photos", "/remove"} {
		g.cWant(204, "ann", "POST", u+x, `{`+ids(1000)+`}`)
		g.cWant(400, "ann", "POST", u+x, `{`+ids(1001)+`}`)
	}
	g.cWant(404, "ann", "GET", "/api/collections/abc/photos", "")
	g.cWant(404, "ann", "DELETE", "/api/collections/999", "")
	if l := g.cList("ann"); len(l) != 2 {
		t.Fatal("a refused collection was saved anyway:", l)
	}
}

func TestGridCollection(t *testing.T) {
	g := newGallery(t)
	g.put("ann", "a.jpg", "a")
	g.put("ann", "Layouts/other.jpg", "not made here")
	if l := g.cList("ann"); len(l) != 0 {
		t.Fatal("no grid yet", l)
	}
	first := g.put("ann", "Layouts/Grid_1.jpg", "one")
	g.put("ann", "Layouts/Grid_2.jpg", "two")
	l := g.cList("ann")
	if len(l) != 1 || l[0].Name != "Grid Maker" || l[0].Count != 2 {
		t.Fatal("one collection with both", l)
	}
	if b := g.cList("bob"); len(b) != 0 {
		t.Fatal("bob sees", b)
	}
	g.ok("ann", "POST", fmt.Sprintf("/api/collections/%d/remove", l[0].ID), ids(first))
	g.ScanAll()
	if l = g.cList("ann"); l[0].Count != 1 {
		t.Fatal("what was taken out must stay out", l)
	}
}
