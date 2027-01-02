package photos

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A browser may keep ann's photos; hidden, deleted, changed ones and bob's have to go.
func TestKept(t *testing.T) {
	g := newGallery(t)
	a, b, c, x := g.put("ann", "a.jpg", "one"), g.put("ann", "b.jpg", "two"), g.put("ann", "c.jpg", "three"), g.put("bob", "x.jpg", "four")
	mark := func(id int64) (m string) {
		if err := g.DB.QueryRow(`SELECT substr(sha,1,8) FROM photos WHERE id=?`, id).Scan(&m); err != nil || len(m) != 8 {
			t.Fatal(m, err)
		}
		return m
	}
	body := fmt.Sprintf(`{"photos":{"%d":%q,"%d":%q,"%d":%q,"%d":%q}}`, a, mark(a), b, mark(b), c, mark(c), x, mark(x))
	gone := func(want ...int64) {
		t.Helper()
		var r struct{ Gone []int64 }
		if err := json.Unmarshal([]byte(g.ok("ann", "POST", "/api/photos/kept", body)), &r); err != nil {
			t.Fatal(err)
		}
		slices.Sort(r.Gone)
		slices.Sort(want)
		if !slices.Equal(r.Gone, want) {
			t.Fatalf("gone %v, want %v", r.Gone, want)
		}
	}
	gone(x)
	g.ok("ann", "POST", "/api/photos/delete", ids(b))
	if n := g.put("ann", "c.jpg", "three, edited"); n != c {
		t.Fatal("a changed photo keeps its id")
	}
	gone(b, c, x)
	if code, _ := g.do("ann", "POST", "/api/photos/kept", "no"); code != 400 {
		t.Fatal(code)
	}
}

// /small is the made copy, /view the original; what can move or can't be made smaller stays as it is.
func TestSmall(t *testing.T) {
	g := newGallery(t)
	a, m := g.put("ann", "a.jpg", "the original"), g.put("ann", "m.gif", "it moves")
	_ = os.MkdirAll(filepath.Dir(g.cachePath(a, "view")), 0o755)
	_ = os.WriteFile(g.cachePath(a, "view"), []byte("small copy"), 0o644)
	for url, want := range map[string]string{
		fmt.Sprintf("/api/photos/%d/small?v=2", a): "small copy",
		fmt.Sprintf("/api/photos/%d/view?v=2", a):  "the original",
		fmt.Sprintf("/api/photos/%d/small?v=2", m): "it moves",
	} {
		if got := g.ok("ann", "GET", url, ""); got != want {
			t.Errorf("%s: %q, want %q", url, got, want)
		}
	}
	if code, _ := g.do("bob", "GET", fmt.Sprintf("/api/photos/%d/small", a), ""); code != 404 {
		t.Error("bob sees ann's photo", code)
	}
}
