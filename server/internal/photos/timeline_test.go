package photos

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func (g *gallery) tab(user, query string) (paths string, total int, last Photo) {
	g.t.Helper()
	var v struct {
		Photos []Photo
		Total  int
	}
	if err := json.Unmarshal([]byte(g.ok(user, "GET", "/api/photos?"+query, "")), &v); err != nil {
		g.t.Fatal(err)
	}
	for _, p := range v.Photos {
		paths, last = paths+p.Path+" ", p
	}
	return strings.TrimSpace(paths), v.Total, last
}

func (g *gallery) want(user, query, paths string, total int) {
	g.t.Helper()
	if p, n, _ := g.tab(user, query); p != paths || n != total {
		g.t.Errorf("%s: %q (%d), want %q (%d)", query, p, n, paths, total)
	}
}

func TestTabs(t *testing.T) {
	g := newGallery(t)
	a, b := g.put("ann", "a.jpg", "1"), g.put("ann", "clip.mp4", "2")
	g.put("ann", "ScreenShots/x.png", "3")
	g.put("ann", "copy/a.jpg", "1")
	bob := g.put("bob", "b.jpg", "1") // the same picture as ann's
	_, _ = g.DB.Exec(`UPDATE photos SET taken=1000+id`)
	g.want("ann", "", "ScreenShots/x.png clip.mp4 a.jpg", 3)
	g.want("ann", "tab=videos", "clip.mp4", 1)
	g.want("ann", "tab=images", "ScreenShots/x.png a.jpg", 2)
	g.want("ann", "tab=layouts", "", 0)
	g.want("ann", "tab=screenshots", "ScreenShots/x.png", 1)
	_, _ = g.DB.Exec(`UPDATE photos SET taken=5000 WHERE id=?`, a)
	g.want("ann", "tab=recent", "ScreenShots/x.png clip.mp4 a.jpg", 3)
	g.cWant(400, "ann", "GET", "/api/photos?tab=nonsense", "")

	fav := func(user string, on bool, l ...int64) {
		x, _ := json.Marshal(map[string]any{"ids": l, "on": on})
		g.ok(user, "POST", "/api/photos/favorite", string(x))
	}
	fav("ann", true, a, a, b, bob)
	g.want("ann", "tab=favorites", "a.jpg clip.mp4", 2)
	g.want("bob", "tab=favorites", "", 0)
	fav("bob", false, a, b)
	_, _, last := g.tab("ann", "tab=favorites&limit=1")
	if !last.Fav {
		t.Error("the heart is missing")
	}
	g.want("ann", fmt.Sprintf("tab=favorites&limit=1&before=%d&beforeId=%d", last.Taken, last.ID), "clip.mp4", 2)
	_ = os.MkdirAll(g.file("ann", "new"), 0o755)
	_ = os.Rename(g.file("ann", "a.jpg"), g.file("ann", "new/a.jpg"))
	_ = os.Remove(g.file("ann", "copy/a.jpg"))
	g.ScanAll()
	if p, n, _ := g.tab("ann", "tab=favorites"); n != 2 || !strings.Contains(p, "new/a.jpg") {
		t.Error("a favourite must survive a move:", p)
	}
	fav("ann", false, b)
	if _, n, _ := g.tab("ann", "tab=favorites"); n != 1 {
		t.Error(n)
	}
	g.cWant(400, "ann", "POST", "/api/photos/favorite", `{"on":true,"ids":[`+strings.Repeat("1,", 1000)+`1]}`)
}

func TestOnThisDay(t *testing.T) {
	g := newGallery(t)
	now := time.Now()
	for i, c := range []struct {
		name string
		at   time.Time
	}{{"today.jpg", now}, {"year.jpg", now.AddDate(-1, 0, 0)}, {"yesterday.jpg", now.AddDate(-1, 0, -1)}, {"four.jpg", now.AddDate(-4, 0, 0)}} {
		id := g.put("ann", c.name, fmt.Sprint(i))
		_, _ = g.DB.Exec(`UPDATE photos SET taken=? WHERE id=?`, c.at.Unix(), id)
	}
	if now.Month() != 2 || now.Day() != 29 {
		g.want("ann", "tab=onthisday", "year.jpg four.jpg", 2)
	}
	_, args, _ := tabFilter("onthisday", time.Date(2028, 2, 29, 12, 0, 0, 0, time.Local))
	if len(args) != 2*9 { // 1992 to 2024
		t.Error("29 February:", len(args)/2, "years")
	}
}

func TestMonths(t *testing.T) {
	g := newGallery(t)
	for i, d := range []time.Time{time.Date(2026, 1, 1, 0, 30, 0, 0, time.Local), time.Date(2025, 12, 31, 23, 30, 0, 0, time.Local), time.Date(2025, 12, 2, 0, 0, 0, 0, time.Local)} {
		_, _ = g.DB.Exec(`UPDATE photos SET taken=? WHERE id=?`, d.Unix(), g.put("ann", fmt.Sprint(i, ".jpg"), fmt.Sprint(i)))
	}
	g.put("ann", "copy.jpg", "2")
	_, _ = g.DB.Exec(`UPDATE photos SET taken=(SELECT taken FROM photos WHERE path='2.jpg') WHERE path='copy.jpg'`)
	if b := g.ok("ann", "GET", "/api/photos/months", ""); !strings.Contains(b, `"year":2026,"month":1,"count":1`) || !strings.Contains(b, `"year":2025,"month":12,"count":2`) {
		t.Fatal(b)
	}
}
