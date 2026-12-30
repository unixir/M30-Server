package photos

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSharing(t *testing.T) {
	g := newGallery(t)
	_, _ = g.DB.Exec(`INSERT INTO users(id,name,hash,created,guest) VALUES(3,'guest','x',0,1)`)
	a, other, b := g.put("ann", "secret-folder/a.mp4", "one"), g.put("ann", "other.mp4", "private"), g.put("bob", "b.mp4", "two")
	c := g.cNew("ann", fmt.Sprintf(`{"name":"Goa","ids":[%d]}`, a))
	u := fmt.Sprintf("/api/collections/%d", c)
	pic := func(id int64) string { return fmt.Sprintf("%s/photos/%d/view", u, id) }
	g.cWant(404, "bob", "GET", pic(a), "")
	for _, who := range []string{"/members/3", "/members/1", "/members/99"} { // a guest, herself, nobody
		g.cWant(400, "ann", "PUT", u+who, `{"role":"view"}`)
	}
	g.cWant(400, "ann", "PUT", u+"/members/2", `{"role":"owner"}`)
	g.cWant(404, "bob", "PUT", u+"/members/2", `{"role":"add"}`) // can't invite himself
	g.cWant(204, "ann", "PUT", u+"/members/2", `{"role":"view"}`)

	if l := g.cList("bob"); len(l) != 1 || l[0].Name != "Goa" || l[0].Count != 1 || l[0].Cover != a {
		t.Fatal(l)
	}
	if body := g.ok("bob", "GET", u+"/photos", ""); strings.Contains(body, "secret-folder") || !strings.Contains(body, `"by":"ann"`) {
		t.Fatal("the path of somebody else's photo must stay private:", body)
	}
	if body := g.ok("bob", "GET", pic(a), ""); body != "one" {
		t.Fatal(body)
	}
	g.cWant(404, "bob", "GET", pic(other), "") // not in the collection
	g.cWant(404, "bob", "GET", fmt.Sprintf("/api/photos/%d/view", a), "")
	g.cWant(404, "bob", "GET", fmt.Sprintf("%s/photos/%d/original", u, a), "")
	g.cWant(403, "bob", "POST", u+"/photos", ids(b))
	for _, x := range [][2]string{{"PUT", u}, {"DELETE", u}, {"GET", u + "/members"}} { // only the owner
		g.cWant(404, "bob", x[0], x[1], `{"name":"mine now"}`)
	}

	g.cWant(204, "ann", "PUT", u+"/members/2", `{"role":"add"}`)
	g.cWant(204, "bob", "POST", u+"/photos", ids(b, other)) // ann's photo isn't his to add
	g.cWant(204, "bob", "POST", u+"/remove", ids(a))        // nor to take out
	if l := g.cList("ann"); l[0].Count != 2 {
		t.Fatal(l)
	}
	if body := g.ok("ann", "GET", pic(b), ""); body != "two" {
		t.Fatal(body)
	}
	g.ok("ann", "POST", "/api/photos/delete", ids(a)) // gone from the timeline, gone for bob at once
	g.cWant(404, "bob", "GET", pic(a), "")
	g.ok("ann", "POST", "/api/photos/deleted/restore", ids(g.box("ann", "deleted")...))

	g.cWant(204, "bob", "DELETE", u+"/members/2", "") // he leaves and takes his photo with him
	g.cWant(404, "bob", "GET", u+"/photos", "")
	g.cWant(404, "ann", "GET", pic(b), "")
	if l := g.cList("ann"); l[0].Count != 1 || len(g.cList("bob")) != 0 || !exists(g.file("bob", "b.mp4")) {
		t.Fatal(l)
	}
	if body := g.ok("ann", "GET", "/api/photos/people", ""); !strings.Contains(body, "bob") || strings.Contains(body, "guest") {
		t.Fatal(body)
	}
}

func TestSharedPictureHidesThePlace(t *testing.T) {
	g := newGallery(t)
	a, b := g.put("ann", "a.jpg", "original of ann"), g.put("bob", "b.jpg", "original of bob")
	for _, id := range []int64{a, b} { // stands for the converted picture; vips isn't on every PC
		_ = os.MkdirAll(filepath.Dir(g.cachePath(id, "view")), 0o755)
		_ = os.WriteFile(g.cachePath(id, "view"), []byte("without place"), 0o644)
	}
	c := g.cNew("ann", fmt.Sprintf(`{"name":"x","ids":[%d]}`, a))
	u := fmt.Sprintf("/api/collections/%d", c)
	g.ok("ann", "PUT", u+"/members/2", `{"role":"add"}`)
	g.ok("bob", "POST", u+"/photos", ids(b))
	see := func(who string, id int64, want string) {
		t.Helper()
		if body := g.ok(who, "GET", fmt.Sprintf("%s/photos/%d/view", u, id), ""); body != want {
			t.Error(who, id, body)
		}
	}
	see("bob", a, "without place")
	see("ann", a, "original of ann")
	g.ok("ann", "PUT", u, `{"place":true}`)
	see("bob", a, "original of ann")
	see("ann", b, "without place") // ann can't decide that for bob's photo
}

func TestPlace(t *testing.T) {
	gps := func(lat, latRef, lon, lonRef string) map[string]string {
		return map[string]string{"exif-ifd3-GPSLatitude": lat, "exif-ifd3-GPSLatitudeRef": latRef, "exif-ifd3-GPSLongitude": lon, "exif-ifd3-GPSLongitudeRef": lonRef}
	}
	for _, c := range []struct {
		h        map[string]string
		lat, lon float64
		ok       bool
	}{
		{gps("18/1 31/1 1272/100 (18, 31, 12.72, Rational, 3 components, 24 bytes)", "N (N, ASCII, 2 components, 2 bytes)", "73/1 51/1 2412/100 (73, 51, 24.12, Rational)", "E (E, ASCII)"), 18.5202, 73.8567, true},
		{gps("33/1 51/1 0/1", "S", "151/1 12/1 0/1", "W"), -33.85, -151.2, true},
		{gps("0/1 0/1 0/1", "N", "0/1 0/1 0/1", "E"), 0, 0, false},
		{gps("0/0 0/0 0/0", "N", "1/1 0/1 0/1", "E"), 0, 0, false},
		{gps("95/1 0/1 0/1", "N", "1/1 0/1 0/1", "E"), 0, 0, false},
		{map[string]string{"TAG:location": "+18.5202-073.8567+560.000/"}, 18.5202, -73.8567, true},
		{map[string]string{}, 0, 0, false},
	} {
		lat, lon, ok := place(c.h)
		if ok != c.ok || ok && (fmt.Sprintf("%.4f %.4f", lat, lon) != fmt.Sprintf("%.4f %.4f", c.lat, c.lon)) {
			t.Error(c.h, lat, lon, ok)
		}
	}
}

func TestMapOnlyMineAndVisible(t *testing.T) {
	g := newGallery(t)
	a, b := g.put("ann", "a.jpg", "one"), g.put("ann", "b.jpg", "two")
	g.put("bob", "c.jpg", "three")
	_, _ = g.DB.Exec(`UPDATE photos SET lat=18.5,lon=73.8,geo=1`)
	g.ok("ann", "POST", "/api/photos/delete", ids(b))
	if body := g.ok("ann", "GET", "/api/photos/map", ""); strings.Count(body, `"id"`) != 1 || !strings.Contains(body, fmt.Sprintf(`"id":%d,`, a)) {
		t.Fatal(body)
	}
}

func TestTiles(t *testing.T) {
	g := newGallery(t)
	asked, answer := 0, "\x89PNG\r\n\x1a\nmap"
	osm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path != "/3/4/5.png" || !strings.Contains(r.UserAgent(), "M30Cloud") {
			t.Error(r.URL.Path, r.UserAgent())
		}
		_, _ = w.Write([]byte(answer))
	}))
	defer osm.Close()
	g.tileSource = osm.URL
	for _, bad := range []string{"20/0/0", "3/8/0", "3/0/8", "3/-1/0", "a/0/0", "3/1/..%2f..%2fx"} {
		g.cWant(400, "ann", "GET", "/api/photos/tile/"+bad, "")
	}
	for range 2 {
		if body := g.ok("ann", "GET", "/api/photos/tile/3/4/5", ""); body != answer {
			t.Fatal(body)
		}
	}
	if asked != 1 {
		t.Fatal("the second time must come from the disk:", asked)
	}
	file := filepath.Join(g.Data, "cache", "tiles", "3", "4-5.png")
	old := time.Now().Add(-tileFresh - time.Hour)
	_ = os.Chtimes(file, old, old)
	answer = "<html>error" // not a picture: the old one stays
	if body := g.ok("ann", "GET", "/api/photos/tile/3/4/5", ""); !strings.HasPrefix(body, "\x89PNG") || asked != 2 {
		t.Fatal(body, asked)
	}
	g.trimTiles(5)
	if exists(file) {
		t.Fatal("too many tiles must go")
	}
	g.cWant(502, "ann", "GET", "/api/photos/tile/3/4/5", "")
}
