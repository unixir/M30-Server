package media

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/access"
	"m30cloud/internal/auth"
	"m30cloud/internal/drive"
	"m30cloud/internal/httpx"
)

type progress struct {
	Pos, Dur float64
	Updated  int64
}

func (s *Service) progressFor(uid int64) map[string]progress {
	out := map[string]progress{}
	rows, err := s.DB.Query(`SELECT path,pos,dur,updated FROM progress WHERE user_id=?`, uid)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p progress
		var rel string
		_ = rows.Scan(&rel, &p.Pos, &p.Dur, &p.Updated)
		out[rel] = p
	}
	return out
}

// store keeps a user's position. Under 10 s is noise; past 95% the movie counts as finished and is forgotten.
func (s *Service) store(uid int64, rel string, pos, dur float64) {
	switch {
	case dur > 0 && pos >= dur*0.95:
		_, _ = s.DB.Exec(`DELETE FROM progress WHERE user_id=? AND path=?`, uid, rel)
	case pos >= 10:
		_, _ = s.DB.Exec(`INSERT INTO progress(user_id,path,pos,dur,updated) VALUES(?,?,?,?,?)
			ON CONFLICT(user_id,path) DO UPDATE SET pos=excluded.pos, dur=excluded.dur, updated=excluded.updated`,
			uid, rel, pos, dur, time.Now().Unix())
	}
}

// saveProgress is the web player's report (about every 10 s): POST {path, pos, dur}.
func (s *Service) saveProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	var b struct {
		Path     string
		Pos, Dur float64
	}
	if !httpx.Read(w, r, &b) {
		return
	}
	rel := access.Clean(b.Path)
	if !s.Acc.For(u).Can(rel, false) || b.Pos < 0 || b.Dur < 0 {
		httpx.Error(w, 403, "not allowed")
		return
	}
	s.store(u.ID, rel, b.Pos, b.Dur)
	w.WriteHeader(http.StatusNoContent)
}

// countWriter counts the body bytes sent, keeping the file-copy fast path (sendfile) of the real writer.
type countWriter struct {
	http.ResponseWriter
	n int64
}

func (c *countWriter) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	c.n += int64(n)
	return n, err
}

func (c *countWriter) ReadFrom(r io.Reader) (int64, error) {
	var n int64
	var err error
	if rf, ok := c.ResponseWriter.(io.ReaderFrom); ok {
		n, err = rf.ReadFrom(r)
	} else {
		n, err = io.Copy(struct{ io.Writer }{c.ResponseWriter}, r)
	}
	c.n += n
	return n, err
}

func (c *countWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// rangeStart is the first byte of "bytes=N-..." (0 if absent or odd).
func rangeStart(h string) int64 {
	h = strings.TrimPrefix(h, "bytes=")
	n, _ := strconv.ParseInt(strings.SplitN(h, "-", 2)[0], 10, 64)
	return max(n, 0)
}

// serveTracked streams the file, then estimates where the viewer stopped from the bytes served
// (offset / size * duration, i.e. offset / average bitrate) and stores it like the web player does.
// shortcut: saved when the connection ends, not while it runs, and the player's read-ahead buffer is
// counted as watched; fine for resuming within a minute or so, upgrade if that proves too coarse.
func (s *Service) serveTracked(w http.ResponseWriter, r *http.Request, uid int64, rel, p string) {
	cw := &countWriter{ResponseWriter: w}
	start := rangeStart(r.Header.Get("Range"))
	drive.ServeFile(cw, r, p, true)
	st, err := os.Stat(p)
	if err != nil || st.Size() == 0 || cw.n == 0 {
		return
	}
	if dur := s.duration(p, st); dur > 0 {
		s.store(uid, rel, float64(start+cw.n)/float64(st.Size())*dur, dur)
	}
}

var durCache sync.Map // path+mtime -> seconds

// duration asks ffprobe once per file version (it only reads the container header).
func (s *Service) duration(p string, st os.FileInfo) float64 {
	if s.Dur != nil { // test hook
		return s.Dur(p)
	}
	key := p + "|" + st.ModTime().String()
	if v, ok := durCache.Load(key); ok {
		return v.(float64)
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", p).Output()
	d, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err == nil && d > 0 {
		durCache.Store(key, d)
	}
	return d
}
