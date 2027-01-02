package photos

import (
	"cmp"
	"encoding/binary"
	"image"
	"image/jpeg"
	"log"
	"math"
	"math/bits"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

// A print is what similar photos have in common: 256 bits that say where the picture gets brighter from left to
// right on a 16x16 grid, then the average colours of a 4x4 grid.
const printLen = 32 + 4*4*3

// averages shrinks a picture to w x h average colours, 0 to 255.
func averages(m image.Image, w, h int) [][3]float64 {
	b, out := m.Bounds(), make([][3]float64, 0, w*h)
	for cy := range h {
		for cx := range w {
			x0, y0 := cx*b.Dx()/w, cy*b.Dy()/h
			x1, y1 := max(x0+1, (cx+1)*b.Dx()/w), max(y0+1, (cy+1)*b.Dy()/h)
			var c [3]float64
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					r, g, bl, _ := m.At(b.Min.X+x, b.Min.Y+y).RGBA()
					c[0], c[1], c[2] = c[0]+float64(r), c[1]+float64(g), c[2]+float64(bl)
				}
			}
			n := float64((x1-x0)*(y1-y0)) * 257
			out = append(out, [3]float64{c[0] / n, c[1] / n, c[2] / n})
		}
	}
	return out
}

func fingerprint(m image.Image) []byte {
	out, grid := make([]byte, printLen), averages(m, 17, 16)
	light := func(i int) float64 { return 0.299*grid[i][0] + 0.587*grid[i][1] + 0.114*grid[i][2] }
	for i := range 256 {
		if at := i/16*17 + i%16; light(at+1) > light(at)+1 { // +1: noise in a plain sky is no edge
			out[i/8] |= 1 << (i % 8)
		}
	}
	for i, c := range averages(m, 4, 4) {
		for k := range 3 {
			out[32+i*3+k] = byte(math.Round(c[k]))
		}
	}
	return out
}

type print struct {
	edges  [4]uint64
	colour []byte
	plain  bool // hardly any edges: a dark or empty picture, which looks like every other one
}

func readPrint(b []byte) (p print) {
	n := 0
	for i := range p.edges {
		p.edges[i] = binary.LittleEndian.Uint64(b[i*8:])
		n += bits.OnesCount64(p.edges[i])
	}
	p.colour, p.plain = b[32:], n < 12
	return p
}

// apart compares two prints: how many edges differ, and by how much the colours do on average.
func apart(a, b *print, maxEdges int) (edges int, colour float64) {
	for i := range a.edges {
		if edges += bits.OnesCount64(a.edges[i] ^ b.edges[i]); edges > maxEdges {
			return edges, 255
		}
	}
	sum := 0
	for i := range a.colour {
		d := int(a.colour[i]) - int(b.colour[i])
		sum += max(d, -d)
	}
	return edges, float64(sum) / float64(len(a.colour))
}

// How alike is similar, measured on photographs that were shifted, zoomed, brightened and made smaller:
// a copy differs in up to 29 edges, the next shot of the same scene in about 100, another picture in about 128.
const (
	shotsWithin = 10 * 60 // seconds between two shots of the same scene
	copyEdges   = 24
	printBudget = 2 * time.Minute
)

type candidate struct {
	Photo
	Size   int64 `json:"size"` // of all copies: that much is freed
	print  print
	screen bool
}

// similar reports whether b looks like a. Shots of one scene may differ more than copies found anywhere. Screenshots
// must match almost exactly: two pages of the same chat look alike but don't say the same.
func similar(a, b *candidate) bool {
	edges, colour := copyEdges, 4.0
	switch {
	case a.screen || b.screen:
		edges, colour = 6, 2
	case a.print.plain || b.print.plain:
		edges, colour = 6, 3
	case max(a.Taken-b.Taken, b.Taken-a.Taken) <= shotsWithin:
		edges, colour = 100, 14
	}
	e, c := apart(&a.print, &b.print, edges)
	return e <= edges && c <= colour
}

// groups takes photos sorted by time and puts each with the first one it looks like. It never goes by a chain of neighbours, whose ends
// would have nothing in common. The best photo comes first: a favourite, else the largest file.
func groups(list []candidate) [][]candidate {
	var all [][]candidate
	type first struct { // a quarter of the edges is enough to rule most of them out, without a look at the rest
		edges uint64
		taken int64
	}
	var firsts []first
next:
	for i := range list {
		e, t := list[i].print.edges[0], list[i].Taken
		for k := len(all) - 1; k >= 0; k-- {
			if bits.OnesCount64(firsts[k].edges^e) > copyEdges && t-firsts[k].taken > shotsWithin { // list is sorted by time
				continue
			}
			if similar(&all[k][0], &list[i]) {
				all[k] = append(all[k], list[i])
				continue next
			}
		}
		all, firsts = append(all, list[i:i+1:i+1]), append(firsts, first{e, t})
	}
	all = slices.DeleteFunc(all, func(g []candidate) bool { return len(g) < 2 })
	for _, g := range all {
		slices.SortStableFunc(g, func(a, b candidate) int {
			if a.Fav != b.Fav {
				if a.Fav {
					return -1
				}
				return 1
			}
			return cmp.Compare(b.Size, a.Size)
		})
	}
	extra := func(g []candidate) (n int64) {
		for _, c := range g[1:] {
			n += c.Size
		}
		return n
	}
	slices.SortStableFunc(all, func(a, b []candidate) int { return cmp.Compare(extra(b), extra(a)) })
	return all
}

// similarPhotos lists groups of photos that look alike, those that free the most space first.
func (s *Service) similarPhotos(w http.ResponseWriter, r *http.Request) {
	uid := auth.FromContext(r.Context()).ID
	var waiting int
	if failed(w, s.DB.QueryRow(`SELECT COUNT(*) FROM photos WHERE user_id=? AND kind='image' AND print IS NULL`, uid).Scan(&waiting)) {
		return
	}
	rows, err := s.DB.Query(`SELECT MIN(id),path,taken,kind,substr(sha,1,8),SUM(size),print,
		EXISTS(SELECT 1 FROM photo_favorites f WHERE f.user_id=p.user_id AND f.sha=p.sha)
		FROM photos p WHERE user_id=? AND length(print)=? GROUP BY sha ORDER BY taken`, uid, printLen)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	var list []candidate
	for rows.Next() {
		var c candidate
		var b []byte
		if failed(w, rows.Scan(&c.ID, &c.Path, &c.Taken, &c.Kind, &c.V, &c.Size, &b, &c.Fav)) {
			return
		}
		c.print = readPrint(b)
		p := strings.ToLower(c.Path)
		c.screen = strings.Contains(p, "screenshot") || strings.HasSuffix(p, ".png") // an iPhone's have no other sign
		list = append(list, c)
	}
	if failed(w, rows.Err()) {
		return
	}
	rows.Close() // the grouping takes a moment and must not keep the only connection
	out := groups(list)
	if out == nil {
		out = [][]candidate{}
	}
	httpx.JSON(w, 200, map[string]any{"groups": out, "waiting": waiting})
}

// readPrints makes the prints that are missing, for at most budget and only until there is something new to scan.
func (s *Service) readPrints(budget, pause time.Duration) {
	for end := time.Now().Add(budget); time.Now().Before(end) && len(s.trigger) == 0; time.Sleep(pause) {
		var id int64
		var path, sha, user string
		if s.DB.QueryRow(`SELECT p.id,p.path,p.sha,u.name FROM photos p JOIN users u ON u.id=p.user_id
			WHERE p.kind='image' AND p.print IS NULL ORDER BY p.taken DESC LIMIT 1`).Scan(&id, &path, &sha, &user) != nil {
			return // all done
		}
		// An unreadable picture gets an empty print, so that it isn't tried again and again.
		if _, err := s.DB.Exec(`UPDATE photos SET print=? WHERE id=? AND path=? AND sha=?`,
			s.printOf(filepath.Join(s.home(user), filepath.FromSlash(path))), id, path, sha); err != nil {
			log.Printf("photos: similar: %v", err)
			return
		}
	}
}

// printOf reads the original, not the cached small picture, which can belong to another photo by now.
func (s *Service) printOf(file string) []byte {
	tmp := filepath.Join(s.Data, "cache", "photos", "print.jpg")
	_ = os.Remove(tmp)
	defer os.Remove(tmp)
	if err := s.render(file, tmp, "image", 128); err != nil {
		return []byte{}
	}
	f, err := os.Open(tmp)
	if err != nil {
		return []byte{}
	}
	defer f.Close()
	m, err := jpeg.Decode(f)
	if err != nil {
		return []byte{}
	}
	return fingerprint(m)
}
