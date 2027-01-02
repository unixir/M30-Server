package photos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"m30cloud/internal/auth"
)

func whiteJPEG(w, h int) []byte {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(m, m.Bounds(), image.White, image.Point{}, draw.Src)
	var b bytes.Buffer
	_ = jpeg.Encode(&b, m, nil)
	return b.Bytes()
}

// glass is a see-through PNG with one white spot.
func glass(w, h int, spot image.Rectangle) []byte {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(m, spot, image.White, image.Point{}, draw.Src)
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	return b.Bytes()
}

func (g *gallery) grid(user string, p gridPlan, back []byte) (int, string) {
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	j, _ := json.Marshal(p)
	_ = m.WriteField("plan", string(j))
	f, _ := m.CreateFormFile("back", "back.jpg")
	_, _ = f.Write(back)
	if p.front != nil {
		f, _ = m.CreateFormFile("front", "front.png")
		_, _ = f.Write(p.front)
	}
	for i, c := range p.Cells {
		if c.mask != nil {
			f, _ = m.CreateFormFile(fmt.Sprintf("mask%d", i), "mask.png")
			_, _ = f.Write(c.mask)
		}
	}
	m.Close()
	r := httptest.NewRequest("POST", "/api/photos/gridvideo", &b)
	r.Header.Set("Content-Type", m.FormDataContentType())
	w := httptest.NewRecorder()
	g.mux.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), &auth.User{ID: map[string]int64{"ann": 1, "bob": 2}[user], Name: user})))
	return w.Code, w.Body.String()
}

func full(id int64, x, w float64) gridCell {
	return gridCell{ID: id, X: x, W: w, H: 200, SW: 1, SH: 1}
}

func TestGridRefuses(t *testing.T) {
	g := newGallery(t)
	v, pic := g.put("ann", "v.mp4", "not really a video"), g.put("ann", "p.jpg", "photo")
	ok := gridPlan{W: 400, H: 200, Sound: 0, Cells: []gridCell{full(v, 0, 200)}}
	with := func(f func(*gridPlan)) gridPlan {
		p := ok
		p.Cells = append([]gridCell{}, ok.Cells...)
		f(&p)
		return p
	}
	for name, c := range map[string]struct {
		user string
		p    gridPlan
		back []byte
		want int
	}{
		"bob's hands off":    {"bob", ok, whiteJPEG(400, 200), 404},
		"a photo":            {"ann", with(func(p *gridPlan) { p.Cells[0].ID = pic }), whiteJPEG(400, 200), 404},
		"wrong still":        {"ann", ok, whiteJPEG(300, 200), 422},
		"no still":           {"ann", ok, []byte("x"), 422},
		"odd size":           {"ann", with(func(p *gridPlan) { p.W = 401 }), whiteJPEG(401, 200), 422},
		"too many":           {"ann", with(func(p *gridPlan) { p.Cells = make([]gridCell, 5) }), whiteJPEG(400, 200), 422},
		"nobody":             {"ann", with(func(p *gridPlan) { p.Cells = nil }), whiteJPEG(400, 200), 422},
		"sound of nobody":    {"ann", with(func(p *gridPlan) { p.Sound = 1 }), whiteJPEG(400, 200), 422},
		"outside":            {"ann", with(func(p *gridPlan) { p.Cells[0].X = 300 }), whiteJPEG(400, 200), 422},
		"nothing of it":      {"ann", with(func(p *gridPlan) { p.Cells[0].SW = 0 }), whiteJPEG(400, 200), 422},
		"broken shape":       {"ann", with(func(p *gridPlan) { p.Cells[0].mask = []byte("x") }), whiteJPEG(400, 200), 422},
		"huge shape":         {"ann", with(func(p *gridPlan) { p.Cells[0].mask = glass(2000, 1, image.Rectangle{}) }), whiteJPEG(400, 200), 422},
		"wrong text":         {"ann", with(func(p *gridPlan) { p.front = glass(300, 200, image.Rectangle{}) }), whiteJPEG(400, 200), 422},
		"more than there is": {"ann", with(func(p *gridPlan) { p.Cells[0].SX = 0.5 }), whiteJPEG(400, 200), 422},
	} {
		if code, body := g.grid(c.user, c.p, c.back); code != c.want {
			t.Errorf("%s: %d %s, want %d", name, code, body, c.want)
		}
	}
	// A file that isn't a video: accepted, then the error is there to read, and can be put away.
	if code, body := g.grid("ann", ok, whiteJPEG(400, 200)); code != 202 {
		t.Fatal(code, body)
	}
	if j := g.wait(); j.Error == "" || j.File != "" {
		t.Fatalf("%+v", j)
	}
	g.ok("ann", "DELETE", "/api/photos/gridvideo", "")
	if b := g.ok("ann", "GET", "/api/photos/gridvideo", ""); strings.Contains(b, "error") {
		t.Fatal(b)
	}
}

func (g *gallery) wait() (j gridJob) {
	g.t.Helper()
	for i := 0; i < 600; i++ {
		if err := json.Unmarshal([]byte(g.ok("ann", "GET", "/api/photos/gridvideo", "")), &j); err != nil {
			g.t.Fatal(err)
		}
		if !j.Running {
			return j
		}
		time.Sleep(100 * time.Millisecond)
	}
	g.t.Fatal("never ends")
	return
}

// With a real ffmpeg (on the phone and on GitHub, not on the dev PC): a red video of 1 s and a blue one of 2 s beside a
// white border. Blue, mirrored, is green on its left side.
func TestGridVideo(t *testing.T) {
	for _, n := range []string{"ffmpeg", "ffprobe", "nice"} {
		if _, err := exec.LookPath(n); err != nil {
			t.Skip("no " + n)
		}
	}
	g := newGallery(t)
	ff := func(args ...string) []byte {
		t.Helper()
		c := exec.Command("ffmpeg", append([]string{"-v", "error", "-y"}, args...)...)
		var e bytes.Buffer
		c.Stderr = &e
		b, err := c.Output()
		if err != nil {
			t.Fatal(err, e.String())
		}
		return b
	}
	tmp := t.TempDir()
	red, blue := filepath.Join(tmp, "red.mp4"), filepath.Join(tmp, "blue.mp4")
	ff("-f", "lavfi", "-i", "color=red:s=320x240:r=25:d=1", "-pix_fmt", "yuv420p", "-metadata", "location=+12.3+45.6/", red)
	ff("-f", "lavfi", "-i", "color=blue:s=320x240:r=60:d=2", "-f", "lavfi", "-i", "sine=440:d=2", "-vf", "drawbox=x=160:w=160:h=240:color=lime:t=fill", "-pix_fmt", "yuv420p", "-shortest", blue)
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	r, b := g.put("ann", "red.mp4", read(red)), g.put("ann", "blue.mp4", read(blue))
	m := full(b, 210, 190)
	m.Mirror = true
	if code, body := g.grid("ann", gridPlan{W: 400, H: 200, Sound: 1, Cells: []gridCell{full(r, 0, 190), m}}, whiteJPEG(400, 200)); code != 202 {
		t.Fatal(code, body)
	}
	if code, _ := g.grid("ann", gridPlan{W: 400, H: 200, Sound: -1, Cells: []gridCell{full(r, 0, 190)}}, whiteJPEG(400, 200)); code != 409 {
		t.Error("two at a time:", code)
	}
	j := g.wait()
	if j.Error != "" || !strings.HasPrefix(j.File, "Layouts/Grid_") || j.Done < 0.9 {
		t.Fatalf("%+v", j)
	}
	out := g.file("ann", j.File)
	c, err := probe(context.Background(), out)
	if err != nil || c.Seconds < 1.9 || c.Seconds > 2.2 {
		t.Fatal(c, err)
	}
	all, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type,width,height:format_tags", "-of", "csv=p=0", out).Output()
	if s := string(all); !strings.Contains(s, "video,400,200") || !strings.Contains(s, "audio") || strings.Contains(s, "12.3") {
		t.Errorf("streams: %s", s)
	}
	img, err := png.Decode(bytes.NewReader(ff("-ss", "1.5", "-i", out, "-frames:v", "1", "-f", "image2pipe", "-c:v", "png", "-")))
	if err != nil {
		t.Fatal(err)
	}
	for x, want := range map[int]color.RGBA{90: {255, 0, 0, 0}, 200: {255, 255, 255, 0}, 250: {0, 255, 0, 0}, 360: {0, 0, 255, 0}} { // red again after its first second
		r, g, b, _ := img.At(x, 100).RGBA()
		d := func(a uint32, b uint8) bool { n := int(a>>8) - int(b); return n > -40 && n < 40 }
		if !d(r, want.R) || !d(g, want.G) || !d(b, want.B) {
			t.Errorf("at %d: %s, want %v", x, fmt.Sprint(r>>8, g>>8, b>>8), want)
		}
	}
	// The blue one alone, a quarter turn clockwise (its green right half goes to the bottom), only seen in a
	// shape (half the size, to be enlarged), and something white over everything.
	m = full(b, 0, 200)
	m.Angle, m.mask = math.Pi/2, glass(100, 100, image.Rect(25, 10, 75, 90))
	time.Sleep(time.Second) // the name has the time in it
	if code, body := g.grid("ann", gridPlan{W: 400, H: 200, Sound: -1, Cells: []gridCell{m}, front: glass(400, 200, image.Rect(60, 60, 80, 80))}, whiteJPEG(400, 200)); code != 202 {
		t.Fatal(code, body)
	}
	if j = g.wait(); j.Error != "" {
		t.Fatalf("%+v", j)
	}
	if img, err = png.Decode(bytes.NewReader(ff("-ss", "1", "-i", g.file("ann", j.File), "-frames:v", "1", "-f", "image2pipe", "-c:v", "png", "-"))); err != nil {
		t.Fatal(err)
	}
	for at, want := range map[image.Point][3]int{{100, 70}: {0, 0, 255}, {100, 130}: {0, 255, 0}, {100, 1}: {255, 255, 255}, {300, 100}: {255, 255, 255}, {25, 70}: {255, 255, 255}, {70, 70}: {255, 255, 255}} {
		r, g, b, _ := img.At(at.X, at.Y).RGBA()
		for i, v := range []uint32{r, g, b} {
			if d := int(v>>8) - want[i]; d < -40 || d > 40 {
				t.Errorf("turned and in a shape, at %v: %d %d %d, want %v", at, r>>8, g>>8, b>>8, want)
				break
			}
		}
	}
	g.ScanAll()
	if l := g.cList("ann"); len(l) != 1 || l[0].Name != gridCollection {
		t.Errorf("collections: %+v", l)
	}
}
