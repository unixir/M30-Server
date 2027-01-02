package photos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

const (
	placesPerScan = 200
	tileFresh     = 30 * 24 * time.Hour
	tileMaxBytes  = 200 << 20
)

func (s *Service) placeRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/photos/map", req(http.HandlerFunc(s.photoMap)))
	mux.Handle("GET /api/photos/tile/{z}/{x}/{y}", req(http.HandlerFunc(s.tile)))
	mux.Handle("GET /api/photos/{id}/details", req(http.HandlerFunc(s.details)))
}

// header reads what vipsheader knows about a picture, or ffprobe about a video, as name -> value.
func header(p, kind string) map[string]string {
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	cmd, sep := exec.CommandContext(ctx, "vipsheader", "-a", p), ": "
	if kind == "video" {
		cmd, sep = exec.CommandContext(ctx, "ffprobe", "-v", "quiet", "-select_streams", "v:0", "-show_entries",
			"stream=width,height:format=duration:format_tags", "-of", "default=nw=1", p), "="
	}
	out, _ := cmd.Output() // unreadable: no details
	m := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), sep); ok {
			m[k] = v
		}
	}
	return m
}

// exifText turns `Pixel 9 (Pixel 9, ASCII, 8 components, 8 bytes)` into `Pixel 9`.
func exifText(v string) string {
	if i := strings.LastIndex(v, " ("); i > 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

var iso6709 = regexp.MustCompile(`^([+-]\d{1,2}(?:\.\d+)?)([+-]\d{1,3}(?:\.\d+)?)`)

// place finds the position in what header returned.
func place(h map[string]string) (lat, lon float64, ok bool) {
	for _, k := range []string{"TAG:location", "TAG:com.apple.quicktime.location.ISO6709"} {
		if m := iso6709.FindStringSubmatch(h[k]); m != nil {
			lat, _ = strconv.ParseFloat(m[1], 64)
			lon, _ = strconv.ParseFloat(m[2], 64)
			return lat, lon, goodPlace(lat, lon)
		}
	}
	lat, ok1 := degrees(h["exif-ifd3-GPSLatitude"], h["exif-ifd3-GPSLatitudeRef"], "S")
	lon, ok2 := degrees(h["exif-ifd3-GPSLongitude"], h["exif-ifd3-GPSLongitudeRef"], "W")
	return lat, lon, ok1 && ok2 && goodPlace(lat, lon)
}

// goodPlace refuses what is off the map, and 0/0, which cameras write when they don't know.
func goodPlace(lat, lon float64) bool {
	return math.Abs(lat) <= 90 && math.Abs(lon) <= 180 && (lat != 0 || lon != 0)
}

// degrees reads "18/1 31/1 1272/100 (...)": degrees, minutes, seconds.
func degrees(v, ref, negative string) (float64, bool) {
	parts, sum := strings.Fields(exifText(v)), 0.0
	if len(parts) != 3 {
		return 0, false
	}
	for i, p := range parts {
		a, b, _ := strings.Cut(p, "/")
		num, err1 := strconv.ParseFloat(a, 64)
		den, err2 := strconv.ParseFloat(b, 64)
		if err1 != nil || err2 != nil || den == 0 {
			return 0, false
		}
		sum += num / den / math.Pow(60, float64(i))
	}
	if strings.HasPrefix(ref, negative) {
		sum = -sum
	}
	return sum, true
}

// readPlaces looks up where some of the photos were taken, a few after every scan so that the phone stays cool.
func (s *Service) readPlaces(pause time.Duration) {
	rows, err := s.DB.Query(`SELECT p.id,p.path,p.kind,u.name FROM photos p JOIN users u ON u.id=p.user_id WHERE p.geo=0 ORDER BY p.taken DESC LIMIT ?`, placesPerScan)
	if err != nil {
		log.Printf("photos: places: %v", err)
		return
	}
	type todo struct {
		id               int64
		path, kind, user string
	}
	var list []todo
	for rows.Next() {
		var t todo
		if err := rows.Scan(&t.id, &t.path, &t.kind, &t.user); err == nil {
			list = append(list, t)
		}
	}
	rows.Close()
	for _, t := range list {
		var lat, lon any
		if a, b, ok := place(header(filepath.Join(s.home(t.user), filepath.FromSlash(t.path)), t.kind)); ok {
			lat, lon = a, b
		}
		if _, err := s.DB.Exec(`UPDATE photos SET lat=?,lon=?,geo=1 WHERE id=? AND path=?`, lat, lon, t.id, t.path); err != nil {
			log.Printf("photos: places: %v", err)
			return
		}
		time.Sleep(pause)
	}
}

func (s *Service) photoMap(w http.ResponseWriter, r *http.Request) {
	uid := auth.FromContext(r.Context()).ID
	rows, err := s.DB.Query(`SELECT id,lat,lon,taken,kind,substr(sha,1,8) FROM photos WHERE user_id=? AND lat IS NOT NULL AND lon IS NOT NULL
		AND id IN (SELECT MIN(id) FROM photos WHERE user_id=? GROUP BY sha) ORDER BY taken DESC`, uid, uid)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	type point struct {
		ID    int64   `json:"id"`
		Lat   float64 `json:"lat"`
		Lon   float64 `json:"lon"`
		Taken int64   `json:"taken"`
		Kind  string  `json:"kind"`
		V     string  `json:"v"`
	}
	out := []point{}
	for rows.Next() {
		var p point
		if failed(w, rows.Scan(&p.ID, &p.Lat, &p.Lon, &p.Taken, &p.Kind, &p.V)) {
			return
		}
		out = append(out, p)
	}
	if !failed(w, rows.Err()) {
		httpx.JSON(w, 200, out)
	}
}

func (s *Service) details(w http.ResponseWriter, r *http.Request) {
	_, file, kind, ok := s.lookup(w, r)
	if !ok {
		return
	}
	info, err := os.Stat(file)
	if err != nil {
		httpx.Error(w, 404, "photo not found")
		return
	}
	h := header(file, kind)
	width, _ := strconv.Atoi(h["width"])
	height, _ := strconv.Atoi(h["height"])
	if o := exifText(h["exif-ifd0-Orientation"]); o >= "5" && o <= "8" { // stored on its side
		width, height = height, width
	}
	seconds, _ := strconv.ParseFloat(h["duration"], 64)
	camera := exifText(h["exif-ifd0-Model"])
	if maker := exifText(h["exif-ifd0-Make"]); camera != "" && !strings.HasPrefix(strings.ToLower(camera), strings.ToLower(maker)) {
		camera = maker + " " + camera
	}
	out := map[string]any{"size": info.Size(), "width": width, "height": height, "camera": camera, "seconds": int(seconds)}
	if lat, lon, ok := place(h); ok {
		out["lat"], out["lon"] = lat, lon
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, out)
}

var tileClient = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// tile passes on a piece of the OpenStreetMap map and keeps it, so that other sites never see who looks where.
func (s *Service) tile(w http.ResponseWriter, r *http.Request) {
	var n [3]int
	for i, k := range []string{"z", "x", "y"} {
		v, err := strconv.Atoi(r.PathValue(k))
		if err != nil || v < 0 || i == 0 && v > 19 || i > 0 && v >= 1<<n[0] {
			httpx.Error(w, 400, "no such map tile")
			return
		}
		n[i] = v
	}
	file := filepath.Join(s.Data, "cache", "tiles", strconv.Itoa(n[0]), fmt.Sprintf("%d-%d.png", n[1], n[2]))
	if i, err := os.Stat(file); err != nil || time.Since(i.ModTime()) > tileFresh {
		if err := s.fetchTile(r.Context(), fmt.Sprintf("%s/%d/%d/%d.png", s.tileSource, n[0], n[1], n[2]), file); err != nil && !exists(file) {
			httpx.Error(w, http.StatusBadGateway, "the map can't be loaded right now")
			return
		}
	}
	w.Header().Set("Cache-Control", "private, max-age=604800")
	http.ServeFile(w, r, file)
}

func (s *Service) fetchTile(ctx context.Context, url, file string) error {
	select { // OpenStreetMap allows two connections
	case s.tileSlots <- struct{}{}:
		defer func() { <-s.tileSlots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "M30Cloud/1.0 (self-hosted photo gallery)")
	res, err := tileClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20+1))
	if err != nil {
		return err
	}
	if res.StatusCode != 200 || len(b) > 1<<20 || http.DetectContentType(b) != "image/png" {
		return errors.New("not a map tile: " + res.Status)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "tile")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// trimTiles deletes the oldest tiles when there are more than limit bytes.
func (s *Service) trimTiles(limit int64) {
	type tile struct {
		path string
		size int64
		at   time.Time
	}
	var list []tile
	var sum int64
	_ = filepath.WalkDir(filepath.Join(s.Data, "cache", "tiles"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if i, err := d.Info(); err == nil {
			list, sum = append(list, tile{p, i.Size(), i.ModTime()}), sum+i.Size()
		}
		return nil
	})
	slices.SortFunc(list, func(a, b tile) int { return a.at.Compare(b.at) })
	for i := 0; i < len(list) && sum > limit; i++ {
		if os.Remove(list[i].path) == nil {
			sum -= list[i].size
		}
	}
}
