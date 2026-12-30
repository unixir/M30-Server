package photos

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
)

// scene draws a made-up landscape number n, seen from dx to the side.
func scene(n int, dx, gain float64, w, h int) image.Image {
	m, k := image.NewRGBA(image.Rect(0, 0, w, h)), float64(n)
	for y := range h {
		for x := range w {
			u, v := float64(x)/float64(w)+dx, float64(y)/float64(h)
			f := func(a, b, c float64) uint8 {
				return uint8(gain * (110 + 45*math.Sin(a*k+9*u+3*v) + 45*math.Sin(b*k+c*u-7*v)))
			}
			m.Set(x, y, color.RGBA{f(1.3, 2.1, 14), f(2.7, 0.9, 17), f(0.8, 3.1, 11), 255})
		}
	}
	return m
}

type simGroup []struct {
	ID, Size int64
	Path     string
}

func (g *gallery) similar(user string) (names []string, l []simGroup, waiting int) {
	g.t.Helper()
	var v struct {
		Groups  []simGroup
		Waiting int
	}
	if err := json.Unmarshal([]byte(g.ok(user, "GET", "/api/photos/similar", "")), &v); err != nil {
		g.t.Fatal(err)
	}
	for _, x := range v.Groups {
		s := ""
		for _, p := range x {
			s += strings.TrimSuffix(p.Path, ".jpg") + " "
		}
		names = append(names, strings.TrimSpace(s))
	}
	return names, v.Groups, v.Waiting
}

func TestSimilar(t *testing.T) {
	g := newGallery(t)
	add := func(user, rel string, size int, taken int64, m image.Image) int64 {
		id := g.put(user, rel, rel+strings.Repeat("x", size))
		var p any
		if m != nil {
			p = fingerprint(m)
		}
		if _, err := g.DB.Exec(`UPDATE photos SET taken=?,print=? WHERE id=?`, taken, p, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	const day = 86400
	add("ann", "a1.jpg", 100, 1000, scene(1, 0, 1, 128, 96))
	big := add("ann", "a2.jpg", 900, 1005, scene(1, 0.01, 1.05, 128, 96)) // the next shot, a larger file
	add("ann", "copy.jpg", 50, 90*day, scene(1, 0, 1, 90, 68))            // a smaller copy, saved months later
	add("ann", "later.jpg", 100, 50*day, scene(1, 0.05, 1.1, 128, 96))    // the same place on another day
	add("ann", "other.jpg", 100, 1010, scene(5, 0, 1, 128, 96))           // another picture, seconds later
	add("ann", "screenshot_1.jpg", 5000, 2000, scene(9, 0, 1, 128, 96))
	add("ann", "screenshot_2.jpg", 5000, 2005, scene(9, 0.02, 1, 128, 96)) // looks alike, says something else
	add("ann", "new.jpg", 100, 3000, nil)
	add("bob", "b1.jpg", 100, 1000, scene(1, 0, 1, 128, 96))

	names, l, waiting := g.similar("ann")
	if fmt.Sprint(names) != "[a2 a1 copy]" || waiting != 1 || l[0][0].Size != int64(900+len("a2.jpg")) {
		t.Fatal(names, waiting, l)
	}
	if n, _, _ := g.similar("bob"); n != nil {
		t.Fatal("bob sees", n)
	}

	fav := l[0][2].ID
	g.ok("ann", "POST", "/api/photos/favorite", fmt.Sprintf(`{"ids":[%d],"on":true}`, fav))
	if names, _, _ = g.similar("ann"); names[0] != "copy a2 a1" {
		t.Fatal("a favourite comes first:", names)
	}
	g.ok("ann", "POST", "/api/photos/delete", ids(big, l[0][1].ID))
	if names, _, _ = g.similar("ann"); names != nil {
		t.Fatal("one alone is no group:", names)
	}
	g.put("ann", "copy.jpg", "now another picture") // same name, new content
	if _, _, waiting = g.similar("ann"); waiting != 2 {
		t.Fatal("a changed file needs a new print", waiting)
	}
	g.readPrints(printBudget, 0) // no picture at all: marked as unreadable, and it comes to an end
	if _, _, waiting = g.similar("ann"); waiting != 0 {
		t.Fatal("still waiting", waiting)
	}
}

func TestSimilarPlain(t *testing.T) {
	dark := func(v uint8) candidate {
		m := image.NewRGBA(image.Rect(0, 0, 64, 48))
		for i := range m.Pix {
			m.Pix[i] = v
		}
		return candidate{print: readPrint(fingerprint(m))}
	}
	a, b := dark(5), dark(40)
	if !a.print.plain || similar(&a, &b) {
		t.Fatal("two empty pictures of different brightness are not similar")
	}
}
