package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base32"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"

	"m30cloud/internal/drive"
)

// Code is an 8-character link id, short enough to type on a TV remote. Like Token it is an HMAC of the
// path, so it can't be guessed; the server is only reachable over the tailnet, which makes 40 bits plenty.
func (s *Service) Code(rel string) string {
	m := hmac.New(sha256.New, s.Secret)
	m.Write([]byte("code:" + rel))
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(m.Sum(nil))[:8])
}

// eachMovie walks the library, skipping incoming/ downloads, dot folders and "sample" clips.
func (s *Service) eachMovie(fn func(p, rel string, de fs.DirEntry)) {
	_ = filepath.WalkDir(s.Root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if de.IsDir() && (de.Name() == "incoming" || strings.HasPrefix(de.Name(), ".")) && p != s.Root {
			return filepath.SkipDir
		}
		if de.IsDir() || !IsVideo(de.Name()) || strings.Contains(strings.ToLower(de.Name()), "sample") {
			return nil
		}
		rel, _ := filepath.Rel(s.Root, p)
		fn(p, filepath.ToSlash(rel), de)
		return nil
	})
}

// find resolves a link id back to a movie by walking the library.
// shortcut: a full walk per request; fine for a personal library, add a cache if the library reaches thousands of files.
func (s *Service) find(code string) (p, rel string, ok bool) {
	s.eachMovie(func(pp, r string, _ fs.DirEntry) {
		if !ok && hmac.Equal([]byte(code), []byte(s.Code(r))) {
			p, rel, ok = pp, r, true
		}
	})
	return
}

// short serves the movie itself: GET /v/<code>.
func (s *Service) short(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.find(r.PathValue("code"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	drive.ServeFile(w, r, p, true)
}
