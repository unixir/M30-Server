package photos

// Photo grids with videos. The page draws everything that stands still: border and photos as one JPEG, the shape of a
// video and the text over all of it as PNGs. ffmpeg puts them together. Measured on the M30 at 1080x1080: about 2 s of work per second of video for one
// Full HD video, 4 s for four of them, 7 s for two in 4K.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/drive"
	"m30cloud/internal/httpx"
)

const (
	gridVideos  = 4    // in one grid
	gridSeconds = 60.0 // the longest result
	gridSide    = 1920
	gridTime    = 45 * time.Minute
)

// gridCell is a video: where it goes in the grid (pixels) and which part of it is seen (0 to 1). Turned by Angle
// (radians, clockwise), that part is the upright box around the turned cell, see box() in layout.ts.
type gridCell struct {
	ID             int64
	X, Y, W, H     float64
	SX, SY, SW, SH float64
	Mirror, Flip   bool
	Angle          float64

	file string
	info clip
	mask []byte // a PNG, as see-through as the video shall be; none = all of it is seen
}

type gridPlan struct {
	W, H  int
	Sound int // which of the cells is heard, -1 = none
	Cells []gridCell

	back, front []byte // a JPEG behind the videos, a PNG over them (or none)
}

type clip struct {
	Seconds float64
	HDR     bool
	Matrix  string // how its colours are stored
}

type gridJob struct {
	Running bool    `json:"running"`
	Done    float64 `json:"done"` // 0 to 1
	Error   string  `json:"error,omitempty"`
	File    string  `json:"file,omitempty"` // in the photos folder, when it is finished
	stop    context.CancelFunc
}

type grids struct {
	mu   sync.Mutex
	jobs map[int64]*gridJob // the last one of each user. shortcut: a restart of the app forgets a running one
	turn sync.Mutex         // one is made at a time
}

func (s *Service) gridRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	_ = os.RemoveAll(s.gridDir()) // what a restart left behind
	mux.Handle("GET /api/photos/gridvideo", req(http.HandlerFunc(s.gridState)))
	mux.Handle("POST /api/photos/gridvideo", req(http.HandlerFunc(s.gridStart)))
	mux.Handle("DELETE /api/photos/gridvideo", req(http.HandlerFunc(s.gridStop)))
}

func (s *Service) gridDir() string { return filepath.Join(s.Data, "cache", "gridvideo") }

// GridBusy reports whether a video grid of this user is being made.
func (s *Service) GridBusy(uid int64) bool {
	s.grids.mu.Lock()
	defer s.grids.mu.Unlock()
	j := s.grids.jobs[uid]
	return j != nil && j.Running
}

func (s *Service) gridState(w http.ResponseWriter, r *http.Request) {
	s.grids.mu.Lock()
	var j gridJob
	if p := s.grids.jobs[auth.FromContext(r.Context()).ID]; p != nil {
		j = *p
	}
	s.grids.mu.Unlock()
	httpx.JSON(w, 200, j)
}

// gridStop stops a running job, or forgets what became of the last one.
func (s *Service) gridStop(w http.ResponseWriter, r *http.Request) {
	uid := auth.FromContext(r.Context()).ID
	s.grids.mu.Lock()
	if j := s.grids.jobs[uid]; j != nil && j.Running {
		j.stop()
	} else {
		delete(s.grids.jobs, uid)
	}
	s.grids.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// gridStart takes the plan and the still pictures (back, front, mask0, mask1, ...), and answers before the video is made.
func (s *Service) gridStart(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	var p gridPlan
	if err := r.ParseMultipartForm(20 << 20); err != nil || json.Unmarshal([]byte(r.FormValue("plan")), &p) != nil {
		httpx.Error(w, 400, "the grid didn't arrive completely")
		return
	}
	p.back, p.front = part(r, "back"), part(r, "front")
	for i := range p.Cells {
		p.Cells[i].mask = part(r, fmt.Sprintf("mask%d", i))
	}
	if err := p.check(); err != nil {
		httpx.Error(w, 422, err.Error())
		return
	}
	for i := range p.Cells {
		c := &p.Cells[i]
		var rel string
		if s.DB.QueryRow(`SELECT path FROM photos WHERE id=? AND user_id=? AND kind='video'`, c.ID, u.ID).Scan(&rel) != nil {
			httpx.Error(w, 404, "one of the videos is gone")
			return
		}
		file, err := drive.SafeJoin(s.home(u.Name), rel)
		if failed(w, err) {
			return
		}
		c.file = file
	}
	ctx, stop := context.WithTimeout(context.Background(), gridTime)
	s.grids.mu.Lock()
	if j := s.grids.jobs[u.ID]; j != nil && j.Running {
		s.grids.mu.Unlock()
		stop()
		httpx.Error(w, 409, "your last video grid is still being made")
		return
	}
	if s.grids.jobs == nil {
		s.grids.jobs = map[int64]*gridJob{}
	}
	j := &gridJob{Running: true, stop: stop}
	s.grids.jobs[u.ID] = j
	s.grids.mu.Unlock()
	go func() {
		defer stop()
		file, err := s.makeGrid(ctx, u.Name, p, func(part float64) {
			s.grids.mu.Lock()
			j.Done = part
			s.grids.mu.Unlock()
		})
		s.grids.mu.Lock()
		defer s.grids.mu.Unlock()
		j.Running, j.File = false, file
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			delete(s.grids.jobs, u.ID)
		case ctx.Err() != nil:
			j.Error = "It took too long. Try shorter or fewer videos."
		case err != nil:
			log.Printf("photos: video grid: %v", err)
			j.Error = err.Error()
		default:
			s.Trigger()
		}
	}()
	w.WriteHeader(http.StatusAccepted)
}

// part is a file of the form, nil if there is none.
func part(r *http.Request, name string) []byte {
	f, _, err := r.FormFile(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(f) // half a picture is refused by check
	return b
}

func (p *gridPlan) check() error {
	if p.W < 2 || p.H < 2 || p.W > gridSide || p.H > gridSide || p.W%2+p.H%2 != 0 {
		return fmt.Errorf("a video grid can have at most %d px", gridSide)
	}
	if c, err := jpeg.DecodeConfig(bytes.NewReader(p.back)); err != nil || c.Width != p.W || c.Height != p.H {
		return errors.New("the still picture doesn't fit the grid")
	}
	if c, err := png.DecodeConfig(bytes.NewReader(p.front)); p.front != nil && (err != nil || c.Width != p.W || c.Height != p.H) {
		return errors.New("the text doesn't fit the grid")
	}
	if len(p.Cells) < 1 || len(p.Cells) > gridVideos {
		return fmt.Errorf("a grid can have up to %d videos", gridVideos)
	}
	if p.Sound < -1 || p.Sound >= len(p.Cells) {
		return errors.New("choose whose sound is used")
	}
	in := func(from, size, all float64) bool {
		return from >= -0.001*all && size > 0.01*all && from+size <= 1.001*all
	} // NaN fails too
	for _, c := range p.Cells {
		if !in(c.X, c.W, float64(p.W)) || !in(c.Y, c.H, float64(p.H)) || !in(c.SX, c.SW, 1) || !in(c.SY, c.SH, 1) || math.Abs(c.Angle) > 7 {
			return errors.New("a video is outside of the grid")
		}
		if m, err := png.DecodeConfig(bytes.NewReader(c.mask)); c.mask != nil && (err != nil || m.Width > gridSide || m.Height > gridSide) {
			return errors.New("the shape of a video can't be read")
		}
	}
	return nil
}

// makeGrid returns the finished file's path in the photos folder.
func (s *Service) makeGrid(ctx context.Context, user string, p gridPlan, done func(float64)) (string, error) {
	s.grids.turn.Lock()
	defer s.grids.turn.Unlock()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err := os.MkdirAll(s.gridDir(), 0o755); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(s.gridDir(), "")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	files := map[string][]byte{"back.jpg": p.back, "front.png": p.front}
	for i, c := range p.Cells {
		files[fmt.Sprintf("mask%d.png", i)] = c.mask
	}
	for name, b := range files {
		if b == nil {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return "", err
		}
	}
	length := 0.0
	for i := range p.Cells {
		if p.Cells[i].info, err = probe(ctx, p.Cells[i].file); err != nil {
			return "", fmt.Errorf("video %d can't be read", i+1)
		}
		length = max(length, p.Cells[i].info.Seconds)
	}
	length = min(length, gridSeconds)
	args := append([]string{"-n", "19", "ffmpeg"}, gridArgs(p, dir, length)...)
	cmd := exec.CommandContext(ctx, "nice", args...)
	var errs bytes.Buffer
	cmd.Stderr = &errs
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	for l := bufio.NewScanner(pipe); l.Scan(); {
		if v, ok := strings.CutPrefix(l.Text(), "out_time_us="); ok {
			if us, err := strconv.ParseFloat(v, 64); err == nil {
				done(min(1, max(0, us/1e6/length)))
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		t := strings.TrimSpace(errs.String())
		return "", fmt.Errorf("the video couldn't be made: %s", t[strings.LastIndex(t, "\n")+1:])
	}
	rel := gridPrefix + time.Now().Format("2006-01-02_15-04-05") + ".mp4"
	to := filepath.Join(s.home(user), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	return rel, os.Rename(filepath.Join(dir, "out.mp4"), to)
}

func probe(ctx context.Context, file string) (c clip, err error) {
	b, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "format=duration:stream=color_transfer,color_space,height", "-of", "json", file).Output()
	if err != nil {
		return c, err
	}
	var v struct {
		Streams []struct {
			Transfer string `json:"color_transfer"`
			Space    string `json:"color_space"`
			Height   int
		}
		Format struct{ Duration string }
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return c, err
	}
	if c.Seconds, _ = strconv.ParseFloat(v.Format.Duration, 64); len(v.Streams) == 0 || !(c.Seconds > 0) {
		return c, errors.New("no video in it")
	}
	if c.Matrix = "auto"; (v.Streams[0].Space == "" || v.Streams[0].Space == "unknown") && v.Streams[0].Height >= 720 {
		c.Matrix = "bt709" // it doesn't say: what players assume for HD
	}
	c.HDR = v.Streams[0].Transfer == "smpte2084" || v.Streams[0].Transfer == "arib-std-b67"
	return c, nil
}

// place is the cell in even pixels, never smaller than it is: no gap may show at an edge.
func (c gridCell) place(p gridPlan) image.Rectangle {
	return image.Rect(2*int(math.Max(0, c.X)/2), 2*int(math.Max(0, c.Y)/2),
		min(p.W, 2*int(math.Ceil((c.X+c.W)/2))), min(p.H, 2*int(math.Ceil((c.Y+c.H)/2))))
}

// gridArgs works with the pictures makeGrid put into dir. The shorter videos start again until the longest one ends.
func gridArgs(p gridPlan, dir string, length float64) []string {
	a := []string{"-hide_banner", "-nostdin", "-y", "-v", "error", "-nostats", "-progress", "pipe:1", "-i", filepath.Join(dir, "back.jpg")}
	f := "[0:v]scale=out_color_matrix=bt709:out_range=tv,format=yuv420p[g0]"
	var pngs []string // come after the videos
	add := func(name string) int {
		pngs = append(pngs, "-i", filepath.Join(dir, name))
		return len(p.Cells) + len(pngs)/2
	}
	for i, c := range p.Cells {
		if c.info.Seconds < length-0.05 {
			a = append(a, "-stream_loop", "-1")
		}
		a = append(a, "-i", c.file)
		r := c.place(p)
		w, h := r.Dx(), r.Dy()
		cos, sin := math.Abs(math.Cos(c.Angle)), math.Abs(math.Sin(c.Angle))
		bw, bh := int(math.Round(float64(w)*cos+float64(h)*sin)), int(math.Round(float64(w)*sin+float64(h)*cos))
		f += fmt.Sprintf(";[%d:v]fps=30,crop=w=iw*%.5f:h=ih*%.5f:x=iw*%.5f:y=ih*%.5f,scale=%d:%d", i+1,
			min(1, c.SW), min(1, c.SH), max(0, c.SX), max(0, c.SY), bw, bh)
		if !c.info.HDR {
			f += fmt.Sprintf(":in_color_matrix=%s:out_color_matrix=bt709:out_range=tv", c.info.Matrix)
		}
		f += ",setsar=1"
		if c.Angle != 0 {
			f += fmt.Sprintf(",rotate=%.5f:ow=%d:oh=%d", c.Angle, w, h)
		}
		if c.Mirror {
			f += ",hflip"
		}
		if c.Flip {
			f += ",vflip"
		}
		if c.info.HDR { // without this its colours are pale
			f += ",zscale=t=linear:npl=203,format=gbrpf32le,zscale=p=bt709,tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv"
		}
		f += fmt.Sprintf(",format=yuv420p[v%d]", i)
		if c.mask != nil {
			f += fmt.Sprintf(";[%d:v]format=rgba,alphaextract,scale=%d:%d[m%d];[v%d][m%d]alphamerge[v%d]", add(fmt.Sprintf("mask%d.png", i)), w, h, i, i, i, i)
		}
		f += fmt.Sprintf(";[g%d][v%d]overlay=%d:%d[g%d]", i, i, r.Min.X, r.Min.Y, i+1)
	}
	last := fmt.Sprintf("[g%d]", len(p.Cells))
	if p.front != nil {
		f += fmt.Sprintf(";[%d:v]scale=out_color_matrix=bt709:out_range=tv,format=yuva420p[front];%s[front]overlay[all]", add("front.png"), last)
		last = "[all]"
	}
	a = append(append(a, pngs...), "-filter_complex", f, "-map", last)
	if p.Sound >= 0 {
		a = append(a, "-map", fmt.Sprintf("%d:a:0?", p.Sound+1), "-c:a", "aac", "-b:a", "160k")
	}
	return append(a, "-map_metadata", "-1", // the place where a video was taken stays out
		"-t", strconv.FormatFloat(length, 'f', 3, 64), "-r", "30", "-c:v", "libx264", "-preset", "veryfast", "-crf", "21", "-pix_fmt", "yuv420p",
		"-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-color_range", "tv", "-movflags", "+faststart", filepath.Join(dir, "out.mp4"))
}
