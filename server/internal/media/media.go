// Package media is the shared movie library: listing, posters, and tokenised HTTP stream links for VLC.
package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"m30cloud/internal/auth"
	"m30cloud/internal/drive"
	"m30cloud/internal/httpx"
)

var videoExt = map[string]bool{".mkv": true, ".mp4": true, ".avi": true, ".mov": true, ".m4v": true,
	".webm": true, ".ts": true, ".wmv": true, ".flv": true, ".mpg": true, ".mpeg": true}

// IsVideo reports whether a file name looks like a playable video.
func IsVideo(name string) bool { return videoExt[strings.ToLower(filepath.Ext(name))] }

type Service struct {
	Root   string // movies folder
	Cache  string // poster cache folder
	Secret []byte // HMAC key for stream tokens
	mu     sync.Mutex
}

func (s *Service) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/movies", req(http.HandlerFunc(s.list)))
	mux.Handle("GET /api/movies/poster", req(http.HandlerFunc(s.poster)))
	mux.Handle("POST /api/movies/delete", req(http.HandlerFunc(s.delete)))
	// No session: VLC can't send cookies. The HMAC token in the URL is the credential.
	mux.HandleFunc("GET /stream/{token}/{path...}", s.stream)
	mux.HandleFunc("GET /subtitle/{token}/{path...}", s.subtitle)
	mux.HandleFunc("GET /v/{code}", s.short)
	mux.Handle("PUT /api/movies/subtitle", req(http.HandlerFunc(s.addSub)))
}

// Token is an unguessable per-file credential, so a stream link only ever opens that one file.
func (s *Service) Token(rel string) string {
	m := hmac.New(sha256.New, s.Secret)
	m.Write([]byte(rel))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

type Movie struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Mtime    int64  `json:"mtime"`
	Stream   string `json:"stream"` // path part of the VLC URL; client prefixes its own origin
	Subs     []Sub  `json:"subs"`
	Short    string `json:"short"`    // /v/<code>: short link to the movie
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	out := []Movie{}
	s.eachMovie(func(p, rel string, de fs.DirEntry) {
		info, err := de.Info()
		if err != nil {
			return
		}
		name := prettyName(de.Name())
		// Torrent releases put "x.mkv" inside "The.Movie.2019.1080p/": the folder has the real title.
		if dir := filepath.Dir(p); filepath.Dir(dir) == filepath.Clean(s.Root) {
			name = prettyName(filepath.Base(dir) + ".dir") // fake extension: prettyName strips one, and "1080p" must not be it
		}
		code := s.Code(rel)
		out = append(out, Movie{
			Path: rel, Name: name, Size: info.Size(), Mtime: info.ModTime().Unix(),
			Stream: "/stream/" + s.Token(rel) + "/" + escapePath(rel), Subs: s.subsFor(p),
			Short: "/v/" + code,
		})
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Mtime > out[j].Mtime })
	httpx.JSON(w, 200, out)
}

// prettyName turns "The.Movie.2019.1080p.WEB.x264.mkv" into "The Movie 2019".
func prettyName(file string) string {
	n := strings.TrimSuffix(file, filepath.Ext(file))
	n = strings.NewReplacer(".", " ", "_", " ").Replace(n)
	words := strings.Fields(n)
	for i, w := range words {
		lw := strings.ToLower(strings.Trim(w, "[]()"))
		if i > 0 && (len(lw) == 4 && lw[0] >= '1' && lw[0] <= '2' && strings.Trim(lw, "0123456789") == "") {
			return strings.Join(words[:i+1], " ")
		}
		switch lw {
		case "1080p", "720p", "2160p", "480p", "4k", "webrip", "web-dl", "bluray", "brrip", "hdrip", "x264", "x265", "hevc":
			return strings.Join(words[:i], " ")
		}
	}
	return strings.Join(words, " ")
}

func escapePath(rel string) string {
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(urlEscape(p), "+", "%20")
	}
	return strings.Join(parts, "/")
}

func urlEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func (s *Service) stream(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	if !hmac.Equal([]byte(r.PathValue("token")), []byte(s.Token(rel))) {
		http.NotFound(w, r)
		return
	}
	p, err := drive.SafeJoin(s.Root, rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	drive.ServeFile(w, r, p, true)
}

// poster serves poster.jpg/folder.jpg/<name>.jpg next to the movie, else a cached ffmpeg frame.
func (s *Service) poster(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	p, err := drive.SafeJoin(s.Root, rel)
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	dir, base := filepath.Dir(p), strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	if dir != s.Root {
		for _, n := range []string{"poster.jpg", "folder.jpg", "cover.jpg", base + ".jpg", "poster.png"} {
			if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
				http.ServeFile(w, r, filepath.Join(dir, n))
				return
			}
		}
	} else if _, err := os.Stat(filepath.Join(dir, base+".jpg")); err == nil {
		http.ServeFile(w, r, filepath.Join(dir, base+".jpg"))
		return
	}
	out := filepath.Join(s.Cache, s.Token(rel)+".jpg")
	if _, err := os.Stat(out); err != nil {
		s.mu.Lock()
		_ = os.MkdirAll(s.Cache, 0o755)
		err = exec.Command("ffmpeg", "-y", "-v", "error", "-ss", "300", "-i", p, "-frames:v", "1",
			"-vf", "scale=480:-2", out).Run()
		if _, serr := os.Stat(out); err != nil || serr != nil {
			err = exec.Command("ffmpeg", "-y", "-v", "error", "-i", p, "-frames:v", "1", "-vf", "scale=480:-2", out).Run()
		}
		s.mu.Unlock()
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	http.ServeFile(w, r, out)
}

func countVideos(dir string) int {
	n := 0
	_ = filepath.WalkDir(dir, func(p string, de fs.DirEntry, err error) error {
		if err == nil && !de.IsDir() && videoExt[strings.ToLower(filepath.Ext(de.Name()))] &&
			!strings.Contains(strings.ToLower(de.Name()), "sample") {
			n++
		}
		return nil
	})
	return n
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request) {
	if !auth.FromContext(r.Context()).Admin {
		httpx.Error(w, 403, "admins only")
		return
	}
	var b struct{ Path string }
	if !httpx.Read(w, r, &b) {
		return
	}
	p, err := drive.SafeJoin(s.Root, b.Path)
	if err != nil || p == s.Root {
		httpx.Error(w, 400, "bad path")
		return
	}
	// A movie alone in its own folder (typical torrent layout) takes the folder with it (subs, nfo,
	// samples). A folder holding other movies is never removed.
	if dir := filepath.Dir(p); dir != s.Root && countVideos(dir) == 1 {
		p = dir
	}
	if err := os.RemoveAll(p); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
