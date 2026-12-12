package media

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"m30cloud/internal/auth"
	"m30cloud/internal/drive"
	"m30cloud/internal/httpx"
)

const maxSubBytes = 5 << 20

type Sub struct {
	Label   string `json:"label"`
	URL     string `json:"url"`
	Path    string `json:"path"` // library-relative, names the file in an embed request
	Default bool   `json:"default,omitempty"`
}

func isSub(name string) bool {
	e := strings.ToLower(filepath.Ext(name))
	return e == ".srt" || e == ".vtt"
}

// subsFor lists the subtitle files that belong to the movie at p. In a folder holding only this movie
// (a torrent folder) every .srt/.vtt in it counts, including Subs/; in a shared folder only files named
// after the movie do.
func (s *Service) subsFor(p string, uid int64) []Sub {
	dir := filepath.Dir(p)
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)))
	alone := dir != s.Root && countVideos(dir) == 1
	subs := []Sub{}
	_ = filepath.WalkDir(dir, func(sp string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if de.IsDir() {
			// Same folder, plus one level down (Subs/); a shared library root is never walked deeper.
			if rel, _ := filepath.Rel(dir, sp); sp != dir && (!alone || strings.Count(rel, string(filepath.Separator)) > 0) {
				return filepath.SkipDir
			}
			return nil
		}
		low := strings.ToLower(de.Name())
		if !isSub(de.Name()) || (!alone && !strings.HasPrefix(low, base)) {
			return nil
		}
		label := strings.Trim(strings.TrimSuffix(de.Name(), filepath.Ext(de.Name())), " ._-")
		if strings.HasPrefix(low, base) {
			label = strings.Trim(label[len(base):], " ._-")
		}
		if label == "" {
			label = "Subtitles"
		}
		rel, _ := filepath.Rel(s.Root, sp)
		rel = filepath.ToSlash(rel)
		subs = append(subs, Sub{Label: label, Path: rel, URL: "/subtitle/" + s.newToken(uid, rel) + "/" + escapePath(rel)})
		return nil
	})
	sort.Slice(subs, func(i, j int) bool { return subs[i].Label < subs[j].Label })
	// Switch one on by default: a track named English/eng, else any English one, never the hearing-impaired
	// variant if there is a choice, else the first.
	score := func(l string) int {
		l = strings.ToLower(l)
		switch {
		case strings.Contains(l, "sdh") || strings.Contains(l, "hearing"):
			return 3
		case l == "english" || l == "eng" || l == "en" || strings.HasPrefix(l, "english") || strings.HasPrefix(l, "eng."):
			return 0
		case strings.Contains(l, "eng"):
			return 1
		}
		return 2
	}
	pick := 0
	for i, x := range subs {
		if score(x.Label) < score(subs[pick].Label) {
			pick = i
		}
	}
	if len(subs) > 0 {
		subs[pick].Default = true
	}
	return subs
}

var srtTime = regexp.MustCompile(`(\d\d:\d\d:\d\d),(\d\d\d)`)

// toVTT turns an SRT file into WebVTT, which is all a <track> accepts.
// shortcut: non-UTF-8 input is read as Latin-1, which garbles a few Windows-1252 symbols (smart quotes); upgrade if that shows up.
func toVTT(b []byte) []byte {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(b) {
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		b = []byte(string(r))
	}
	s := strings.ReplaceAll(strings.ReplaceAll(string(b), "\r\n", "\n"), "\r", "\n")
	if strings.HasPrefix(s, "WEBVTT") {
		return []byte(s)
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if strings.Contains(l, "-->") {
			lines[i] = srtTime.ReplaceAllString(l, "$1.$2")
		}
	}
	return []byte("WEBVTT\n\n" + strings.Join(lines, "\n"))
}

// subtitle serves one subtitle file as WebVTT. Like /stream/, the token in the URL is the credential.
func (s *Service) subtitle(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	p, err := drive.SafeJoin(s.Root, rel)
	u := s.linkUser(r.PathValue("token"), rel)
	if err != nil || !isSub(rel) || u == nil || !s.Acc.For(u).Can(rel, false) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSubBytes))
	if err != nil {
		http.Error(w, "read failed", 500)
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(toVTT(b))
}

// addSub saves an uploaded subtitle next to a movie as "<movie>.<label>.srt|vtt".
func (s *Service) addSub(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	movie, err := drive.SafeJoin(s.Root, q.Get("path"))
	if err == nil && !s.Acc.For(auth.FromContext(r.Context())).Can(q.Get("path"), true) {
		httpx.Error(w, 403, "no write access to this movie")
		return
	}
	if err != nil || !IsVideo(movie) {
		httpx.Error(w, 400, "bad movie path")
		return
	}
	if st, err := os.Stat(movie); err != nil || st.IsDir() {
		httpx.Error(w, 404, "movie not found")
		return
	}
	name := filepath.Base(strings.ReplaceAll(q.Get("name"), "\\", "/"))
	if !isSub(name) {
		httpx.Error(w, 400, "only .srt and .vtt files")
		return
	}
	label := strings.TrimSuffix(name, filepath.Ext(name))
	label = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 32 {
			return '_'
		}
		return r
	}, label)
	if len(label) > 40 {
		label = label[:40]
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSubBytes))
	if err != nil || len(data) == 0 {
		httpx.Error(w, 400, "empty or too large (max 5 MB)")
		return
	}
	stem := strings.TrimSuffix(movie, filepath.Ext(movie)) + "." + label
	ext := strings.ToLower(filepath.Ext(name))
	for i := 1; ; i++ {
		dst := stem + ext
		if i > 1 {
			dst = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			httpx.Error(w, 500, err.Error())
			return
		}
		_, werr := f.Write(data)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			httpx.Error(w, 500, werr.Error())
			return
		}
		break
	}
	w.WriteHeader(http.StatusNoContent)
}
