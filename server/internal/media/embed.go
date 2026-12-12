package media

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"m30cloud/internal/access"
	"m30cloud/internal/auth"
	"m30cloud/internal/drive"
	"m30cloud/internal/httpx"
)

// VLC on the TV only loads subtitle files from the TV's own storage, so the subtitle goes into the MKV
// itself as an extra track (streams copied, nothing re-encoded) and VLC lists it in its subtitle menu.

// embed starts writing one subtitle into a movie: POST {path, sub} -> 202. One job at a time (phone I/O).
func (s *Service) embed(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	var b struct{ Path, Sub string }
	if !httpx.Read(w, r, &b) {
		return
	}
	rel := access.Clean(b.Path)
	p, err := drive.SafeJoin(s.Root, rel)
	if err != nil || !IsVideo(rel) {
		httpx.Error(w, 400, "bad movie path")
		return
	}
	if !s.Acc.For(u).Can(rel, true) {
		httpx.Error(w, 403, "no write access to this movie")
		return
	}
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		httpx.Error(w, 404, "movie not found")
		return
	}
	var sub, label string
	for _, x := range s.subsFor(p, u.ID) {
		if x.Path == access.Clean(b.Sub) {
			sub, label = filepath.Join(s.Root, filepath.FromSlash(x.Path)), x.Label
		}
	}
	if sub == "" {
		httpx.Error(w, 400, "that subtitle does not belong to this movie")
		return
	}
	s.jmu.Lock()
	for _, st := range s.jobs {
		if st == "running" {
			s.jmu.Unlock()
			httpx.Error(w, 409, "another movie is being processed, try again when it is done")
			return
		}
	}
	if s.jobs == nil {
		s.jobs = map[string]string{}
	}
	s.jobs[rel] = "running"
	s.jmu.Unlock()
	go func() {
		dst, err := embedSub(p, sub, label)
		if err == nil && dst != p { // an .mp4 became .mkv: carry resume points, short links and file grants over
			nrel := strings.TrimSuffix(rel, filepath.Ext(rel)) + ".mkv"
			for _, t := range []string{"progress", "links", "grants"} {
				_, _ = s.DB.Exec("UPDATE OR IGNORE "+t+" SET path=? WHERE path=?", nrel, rel)
			}
		}
		s.jmu.Lock()
		defer s.jmu.Unlock()
		if err != nil {
			s.jobs[rel] = "failed: " + err.Error()
		} else {
			delete(s.jobs, rel)
		}
	}()
	w.WriteHeader(http.StatusAccepted)
}

func (s *Service) jobState(rel string) string {
	s.jmu.Lock()
	defer s.jmu.Unlock()
	return s.jobs[rel]
}

// embedSub writes movie+subtitle into "<movie stem>.mkv". The original stays untouched until the new
// file has been written and checked; only then is it replaced. Returns the movie's new path.
func embedSub(movie, sub, label string) (string, error) {
	titles, err := subTitles(movie)
	if err != nil {
		return "", err
	}
	for _, t := range titles {
		if t == label {
			return "", fmt.Errorf("already has a subtitle track named %q", label)
		}
	}
	dst := strings.TrimSuffix(movie, filepath.Ext(movie)) + ".mkv"
	if _, err := os.Stat(dst); dst != movie && err == nil {
		return "", fmt.Errorf("%s already exists", filepath.Base(dst))
	}
	tmp := dst + ".embed.part" // not a video extension, so it never shows up in the library
	raw, err := os.ReadFile(sub)
	if err != nil {
		return "", err
	}
	out, err := exec.Command("ffmpeg", embedArgs(movie, sub, tmp, label, len(titles), !utf8.Valid(raw))...).CombinedOutput()
	if err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("ffmpeg: %s", lastLine(string(out), err))
	}
	if err := verifyEmbed(movie, tmp, len(titles)+1); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return dst, replaceMovie(tmp, movie, dst)
}

// embedArgs: every stream of the movie (minus data streams MKV can't hold) plus the subtitle as the
// last subtitle track, marked default. Only the new track is converted (SRT/VTT text to SRT).
func embedArgs(movie, sub, out, label string, nSubs int, latin1 bool) []string {
	a := []string{"-nostdin", "-v", "error", "-y", "-i", movie}
	if latin1 { // same fallback the web player uses for non-UTF-8 files
		a = append(a, "-sub_charenc", "CP1252")
	}
	n := strconv.Itoa(nSubs)
	a = append(a, "-i", sub, "-map", "0", "-map", "-0:d?", "-map", "1:s:0", "-c", "copy",
		"-c:s:"+n, "srt", "-metadata:s:s:"+n, "title="+label)
	if strings.Contains(strings.ToLower(label), "eng") {
		a = append(a, "-metadata:s:s:"+n, "language=eng")
	}
	return append(a, "-disposition:s:"+n, "default", "-f", "matroska", out)
}

// verifyEmbed checks the new file has the extra subtitle track, the same length and nearly the same size.
func verifyEmbed(orig, tmp string, wantSubs int) error {
	t, err := subTitles(tmp)
	if err != nil || len(t) != wantSubs {
		return fmt.Errorf("new file has %d subtitle tracks, expected %d", len(t), wantSubs)
	}
	so, err1 := os.Stat(orig)
	st, err2 := os.Stat(tmp)
	if err1 != nil || err2 != nil || st.Size() < so.Size()*95/100 {
		return errors.New("new file is smaller than the original")
	}
	if do, dt := probeDuration(orig), probeDuration(tmp); do > 0 && math.Abs(do-dt) > 2 {
		return fmt.Errorf("new file is %.0f s long, original %.0f s", dt, do)
	}
	return nil
}

// replaceMovie puts tmp in place. Same name: one atomic rename, so the movie is never missing. New name
// (an .mp4 becoming .mkv): the original is removed only after the new file is in place.
func replaceMovie(tmp, movie, dst string) error {
	if dst != movie {
		if _, err := os.Stat(dst); err == nil {
			os.Remove(tmp)
			return fmt.Errorf("%s already exists", filepath.Base(dst))
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	if dst != movie {
		return os.Remove(movie)
	}
	return nil
}

// subTitles lists the titles of a file's subtitle tracks ("" for an untitled one).
func subTitles(p string) ([]string, error) {
	// index is always printed, so every track gives one line: "3" or "3,English".
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "s", "-show_entries", "stream=index:stream_tags=title",
		"-of", "csv=p=0", p).Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe: %w", err)
	}
	return parseTitles(string(out)), nil
}

func parseTitles(out string) []string {
	t := []string{}
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			_, title, _ := strings.Cut(l, ",")
			t = append(t, title)
		}
	}
	return t
}

func probeDuration(p string) float64 {
	out, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", p).Output()
	d, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	return d
}

func lastLine(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
		return l
	}
	return err.Error()
}
