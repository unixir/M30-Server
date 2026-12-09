package media

import (
	"crypto/rand"
	"encoding/base32"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

// newCode is a random 8-character id, short enough to type on a TV remote. It is a database row (user, movie,
// expiry), not a signature, so it can be revoked and always acts with its owner's permissions.
func newCode() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.EncodeToString(b)) // 5 bytes = exactly 8 base32 chars
}

// shortLink stores a new short link for u and returns its code.
func (s *Service) shortLink(uid int64, rel string, exp time.Time) (string, error) {
	_, _ = s.DB.Exec(`DELETE FROM links WHERE exp<?`, time.Now().Unix())
	code := newCode()
	_, err := s.DB.Exec(`INSERT INTO links(code,user_id,path,exp) VALUES(?,?,?,?)`, code, uid, rel, exp.Unix())
	return code, err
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

// short serves the movie itself: GET /v/<code>, as the user who made the link, only while it is valid.
func (s *Service) short(w http.ResponseWriter, r *http.Request) {
	var uid, exp int64
	var rel string
	if s.DB.QueryRow(`SELECT user_id,path,exp FROM links WHERE code=?`, r.PathValue("code")).Scan(&uid, &rel, &exp) != nil ||
		time.Now().Unix() > exp {
		http.NotFound(w, r)
		return
	}
	s.serve(w, r, uid, rel)
}
