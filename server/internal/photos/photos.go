// Package photos indexes each user's photos/ folder into a timeline and serves thumbnails.
// Image work is delegated to libvips (vipsthumbnail/vipsheader: JPEG, PNG, HEIC, WebP, auto-rotate)
// and ffmpeg (video), both installed in the container image.
package photos

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"log"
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

var (
	imageExt = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".heic": true, ".heif": true, ".webp": true, ".gif": true}
	videoExt = map[string]bool{".mp4": true, ".mov": true, ".m4v": true, ".3gp": true, ".mkv": true, ".webm": true}
	// Browsers can't show these, so the viewer gets a converted JPEG preview instead of the original.
	needsPreview = map[string]bool{".heic": true, ".heif": true}
	canShrink    = map[string]bool{".jpg": true, ".jpeg": true, ".png": true} // not GIF and WebP: they can move
)

func Kind(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case imageExt[ext]:
		return "image"
	case videoExt[ext]:
		return "video"
	}
	return ""
}

type Service struct {
	DB      *sql.DB
	Data    string
	trigger chan struct{}
	thumbMu sync.Mutex // one conversion at a time; the phone's CPU is the bottleneck

	CheckPassword    func(name, password string) bool // the account password, needed to set the hidden folder's
	moveMu           sync.Mutex                       // held while files move between the timeline and the vault
	tryMu            sync.Mutex
	unlocks          unlocks
	started, emptied time.Time
	tileSource       string
	tileSlots        chan struct{}
	grids            grids
}

func New(db *sql.DB, data string) *Service {
	return &Service{DB: db, Data: data, trigger: make(chan struct{}, 1), started: time.Now(),
		tileSource: "https://tile.openstreetmap.org", tileSlots: make(chan struct{}, 2)}
}

func (s *Service) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/photos", req(http.HandlerFunc(s.list)))
	mux.Handle("POST /api/photos/favorite", req(http.HandlerFunc(s.favorite)))
	mux.Handle("GET /api/photos/months", req(http.HandlerFunc(s.months)))
	mux.Handle("GET /api/photos/similar", req(http.HandlerFunc(s.similarPhotos)))
	mux.Handle("POST /api/photos/kept", req(http.HandlerFunc(s.kept)))
	mux.Handle("GET /api/photos/{id}/thumb", req(http.HandlerFunc(s.thumb)))
	mux.Handle("GET /api/photos/{id}/small", req(http.HandlerFunc(s.view)))
	mux.Handle("GET /api/photos/{id}/view", req(http.HandlerFunc(s.view)))
	mux.Handle("POST /api/photos/rescan", req(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Trigger()
		w.WriteHeader(http.StatusAccepted)
	})))
	s.collectionRoutes(mux, req)
	s.vaultRoutes(mux, req)
	s.hiddenRoutes(mux, req)
	s.sharingRoutes(mux, req)
	s.placeRoutes(mux, req)
	s.gridRoutes(mux, req)
}

// Trigger asks the indexer to rescan soon (coalesces bursts, e.g. a phone syncing 500 photos).
func (s *Service) Trigger() {
	select {
	case s.trigger <- struct{}{}:
	default:
	}
}

// Run rescans every 10 minutes and shortly after any Trigger.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	s.recoverVault()
	s.ScanAll()
	s.readPlaces(50 * time.Millisecond)
	s.readPrints(printBudget, 50*time.Millisecond)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.trigger:
			time.Sleep(15 * time.Second) // let a sync burst finish
		}
		s.ScanAll()
		s.emptyOld(time.Now())
		s.trimTiles(tileMaxBytes)
		s.readPlaces(50 * time.Millisecond)
		s.readPrints(printBudget, 50*time.Millisecond)
	}
}

func (s *Service) ScanAll() {
	rows, err := s.DB.Query(`SELECT id,name FROM users`)
	if err != nil {
		return
	}
	type u struct {
		id   int64
		name string
	}
	var users []u
	for rows.Next() {
		var x u
		_ = rows.Scan(&x.id, &x.name)
		users = append(users, x)
	}
	rows.Close()
	for _, x := range users {
		if err := s.scanUser(x.id, x.name); err != nil {
			log.Printf("photos: scan %s: %v", x.name, err)
		}
	}
}

type known struct {
	id          int64
	size, mtime int64
}

func (s *Service) scanUser(uid int64, name string) error {
	root := filepath.Join(drive.Home(s.Data, name), "photos")
	existing := map[string]known{}
	rows, err := s.DB.Query(`SELECT id,path,size,mtime FROM photos WHERE user_id=?`, uid)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k known
		var p string
		_ = rows.Scan(&k.id, &p, &k.size, &k.mtime)
		existing[p] = k
	}
	rows.Close()

	seen := map[string]bool{}
	err = filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.HasPrefix(de.Name(), ".") {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		kind := Kind(de.Name())
		if de.IsDir() || kind == "" {
			return nil
		}
		info, err := de.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		seen[rel] = true
		if k, ok := existing[rel]; ok && k.size == info.Size() && k.mtime == info.ModTime().Unix() {
			return nil
		}
		sha, err := hashFile(p)
		if err != nil {
			return nil
		}
		taken := TakenAt(p, kind, info.ModTime())
		s.moveMu.Lock()
		defer s.moveMu.Unlock()
		if !exists(p) { // hidden or deleted while it was being read
			return nil
		}
		if s.isHidden(uid, sha) { // a backup app sent a hidden photo again
			if err := s.putAway(vaulted{uid: uid, user: name, box: hidden, path: rel, sha: sha, kind: kind,
				size: info.Size(), mtime: info.ModTime().Unix(), taken: taken.Unix()}); err != nil {
				log.Printf("photos: hide again: %v", err)
			}
			return nil
		}
		_, err = s.DB.Exec(`INSERT INTO photos(user_id,path,size,mtime,taken,kind,sha) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(user_id,path) DO UPDATE SET size=excluded.size, mtime=excluded.mtime,
			taken=excluded.taken, kind=excluded.kind, sha=excluded.sha, geo=0, print=NULL`,
			uid, rel, info.Size(), info.ModTime().Unix(), taken.Unix(), kind, sha)
		if k, ok := existing[rel]; ok { // another picture under the old name: its small pictures are wrong now
			_ = os.Remove(s.cachePath(k.id, "thumb"))
			_ = os.Remove(s.cachePath(k.id, "view"))
		}
		if err == nil && strings.HasPrefix(rel, gridPrefix) {
			err = s.collectGrid(uid, sha)
		}
		return err
	})
	for p, k := range existing {
		if !seen[p] {
			s.dropIndex(k.id, p)
		}
	}
	return err
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// TakenAt reads the capture time from EXIF (images) or container metadata (videos),
// falling back to the file's modification time.
func TakenAt(p, kind string, fallback time.Time) time.Time {
	if kind == "image" {
		out, err := exec.Command("vipsheader", "-f", "exif-ifd2-DateTimeOriginal", p).Output()
		if t, ok := ParseExifTime(string(out)); err == nil && ok {
			return t
		}
	} else {
		out, err := exec.Command("ffprobe", "-v", "quiet", "-show_entries", "format_tags=creation_time",
			"-of", "default=nw=1:nk=1", p).Output()
		if t, perr := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(out))); err == nil && perr == nil {
			return t
		}
	}
	return fallback
}

// ParseExifTime parses vipsheader output such as "2023:05:01 12:34:56 (2023:05:01 12:34:56, ASCII, 20 components)".
func ParseExifTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 19 {
		return time.Time{}, false
	}
	// EXIF has no timezone; treat as local time of the server (IST on this box).
	t, err := time.ParseInLocation("2006:01:02 15:04:05", s[:19], time.Local)
	if err != nil || t.Year() < 1990 {
		return time.Time{}, false
	}
	return t, true
}

func (s *Service) lookup(w http.ResponseWriter, r *http.Request) (id int64, file, kind string, ok bool) {
	u := auth.FromContext(r.Context())
	id, _ = strconv.ParseInt(r.PathValue("id"), 10, 64)
	var rel, mark string
	if err := s.DB.QueryRow(`SELECT path,kind,substr(sha,1,8) FROM photos WHERE id=? AND user_id=?`, id, u.ID).Scan(&rel, &kind, &mark); err != nil {
		httpx.Error(w, 404, "photo not found")
		return 0, "", "", false
	}
	file, err := drive.SafeJoin(filepath.Join(drive.Home(s.Data, u.Name), "photos"), rel)
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return 0, "", "", false
	}
	w.Header().Set("X-Photo", mark)
	return id, file, kind, true
}

// kept tells a browser which of the photos it keeps (id -> mark, see lookup) it has to drop: gone, hidden or changed.
func (s *Service) kept(w http.ResponseWriter, r *http.Request) {
	var b struct{ Photos map[int64]string }
	if !httpx.Read(w, r, &b) {
		return
	}
	rows, err := s.DB.Query(`SELECT id,substr(sha,1,8) FROM photos WHERE user_id=?`, auth.FromContext(r.Context()).ID)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var mark string
		if failed(w, rows.Scan(&id, &mark)) {
			return
		}
		if b.Photos[id] == mark {
			delete(b.Photos, id)
		}
	}
	if failed(w, rows.Err()) { // never "all gone" after half a list
		return
	}
	gone := []int64{}
	for id := range b.Photos {
		gone = append(gone, id)
	}
	httpx.JSON(w, 200, map[string]any{"gone": gone})
}

func (s *Service) cachePath(id int64, variant string) string {
	return filepath.Join(s.Data, "cache", "photos", fmt.Sprintf("%d-%s.jpg", id, variant))
}

func (s *Service) thumb(w http.ResponseWriter, r *http.Request) {
	id, file, kind, ok := s.lookup(w, r)
	if !ok {
		return
	}
	out := s.cachePath(id, "thumb")
	if err := s.render(file, out, kind, 400); err != nil {
		httpx.Error(w, 500, "thumbnail failed")
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeFile(w, r, out)
}

// view serves the original, or at most 2048 px where browsers can't show it or where that is enough (/small).
func (s *Service) view(w http.ResponseWriter, r *http.Request) {
	id, file, kind, ok := s.lookup(w, r)
	if !ok {
		return
	}
	ext := strings.ToLower(filepath.Ext(file))
	small := strings.HasSuffix(r.URL.Path, "/small") // of a video: one picture, for arranging a grid
	if kind == "image" && needsPreview[ext] || small && (canShrink[ext] || kind == "video") {
		out := s.cachePath(id, "view")
		if err := s.render(file, out, kind, 2048); err != nil {
			httpx.Error(w, 500, "preview failed")
			return
		}
		w.Header().Set("Cache-Control", "private, no-cache")
		http.ServeFile(w, r, out)
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache") // asked for again each time: a hidden photo must not stay in a browser
	drive.ServeFile(w, r, file, true)
}

// render produces a JPEG of at most size px on the long edge, cached at out.
func (s *Service) render(src, out, kind string, size int) error {
	if _, err := os.Stat(out); err == nil {
		return nil
	}
	s.thumbMu.Lock()
	defer s.thumbMu.Unlock()
	if _, err := os.Stat(out); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	tmp := out + ".tmp.jpg"
	defer os.Remove(tmp)
	var err error
	if kind == "image" {
		err = exec.Command("vipsthumbnail", src, "--size", fmt.Sprintf("%dx%d>", size, size), "--export-profile", "srgb", "-o", tmp+"[Q=82,strip]").Run()
	} else {
		scale := fmt.Sprintf("scale='min(%d,iw)':-2", size)
		err = exec.Command("ffmpeg", "-y", "-v", "error", "-ss", "1", "-i", src, "-frames:v", "1", "-vf", scale, tmp).Run()
		if _, serr := os.Stat(tmp); err != nil || serr != nil { // clip shorter than 1s
			err = exec.Command("ffmpeg", "-y", "-v", "error", "-i", src, "-frames:v", "1", "-vf", scale, tmp).Run()
		}
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, out)
}
