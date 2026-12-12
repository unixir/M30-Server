package media

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"m30cloud/internal/access"
)

func TestEmbedArgs(t *testing.T) {
	a := strings.Join(embedArgs("m.mkv", "m.English.srt", "m.mkv.embed.part", "English", 2, false), " ")
	for _, want := range []string{"-i m.mkv -i m.English.srt", "-map 0 -map -0:d? -map 1:s:0 -c copy",
		"-c:s:2 srt", "-metadata:s:s:2 title=English", "-metadata:s:s:2 language=eng", "-disposition:s:2 default",
		"-f matroska m.mkv.embed.part"} {
		if !strings.Contains(a, want) {
			t.Errorf("args %q lack %q", a, want)
		}
	}
	if strings.Contains(a, "sub_charenc") || strings.Contains(a, "-c:v") {
		t.Errorf("unexpected re-encode or charset in %q", a)
	}
	a = strings.Join(embedArgs("m.mp4", "s.srt", "o", "Hindi", 0, true), " ")
	if !strings.Contains(a, "-i m.mp4 -sub_charenc CP1252 -i s.srt") || strings.Contains(a, "language") || !strings.Contains(a, "-c:s:0 srt") {
		t.Errorf("latin-1 / non-English args wrong: %q", a)
	}
}

func TestParseTitles(t *testing.T) {
	if got := parseTitles("2,English\n3\n\n"); len(got) != 2 || got[0] != "English" || got[1] != "" {
		t.Errorf("got %q", got)
	}
	if got := parseTitles(""); len(got) != 0 {
		t.Errorf("no tracks: got %q", got)
	}
}

func write(t *testing.T, p, body string) {
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }

func TestReplaceMovie(t *testing.T) {
	d := t.TempDir()
	// Same name: the new file takes the old one's place.
	mkv, tmp := filepath.Join(d, "a.mkv"), filepath.Join(d, "a.mkv.embed.part")
	write(t, mkv, "old")
	write(t, tmp, "new")
	if err := replaceMovie(tmp, mkv, mkv); err != nil || read(mkv) != "new" {
		t.Fatalf("in place: err %v, content %q", err, read(mkv))
	}
	if _, err := os.Stat(tmp); err == nil {
		t.Error("temp file left behind")
	}
	// .mp4 -> .mkv: new file appears, original goes.
	mp4, dst := filepath.Join(d, "b.mp4"), filepath.Join(d, "b.mkv")
	write(t, mp4, "old")
	write(t, dst+".embed.part", "new")
	if err := replaceMovie(dst+".embed.part", mp4, dst); err != nil || read(dst) != "new" {
		t.Fatalf("rename: err %v", err)
	}
	if _, err := os.Stat(mp4); err == nil {
		t.Error("original mp4 not removed")
	}
	// Target already taken: nothing is overwritten, the original stays.
	mp4, dst = filepath.Join(d, "c.mp4"), filepath.Join(d, "c.mkv")
	write(t, mp4, "movie")
	write(t, dst, "someone else's")
	write(t, dst+".embed.part", "new")
	if err := replaceMovie(dst+".embed.part", mp4, dst); err == nil || read(mp4) != "movie" || read(dst) != "someone else's" {
		t.Fatalf("clobbered: err %v", err)
	}
}

// When ffprobe/ffmpeg fail (or are missing, as on the dev PC) the movie is untouched and no temp file stays.
func TestEmbedFailureKeepsOriginal(t *testing.T) {
	d := t.TempDir()
	m, s := filepath.Join(d, "x.mkv"), filepath.Join(d, "x.srt")
	write(t, m, "not really a movie")
	write(t, s, "1\n00:00:01,000 --> 00:00:02,000\nhi\n")
	if _, err := embedSub(m, s, "Subtitles"); err == nil {
		t.Fatal("expected an error for a fake movie")
	}
	if read(m) != "not really a movie" {
		t.Error("original changed")
	}
	if _, err := os.Stat(m + ".embed.part"); err == nil {
		t.Error("temp file left behind")
	}
}

func TestEmbedNeedsWrite(t *testing.T) {
	f := setup(t)
	write(t, filepath.Join(f.s.Root, "Open", "A.srt"), "1\n00:00:01,000 --> 00:00:02,000\nhi\n")
	body := `{"path":"Open/A.mp4","sub":"Open/A.srt"}`
	if w := f.as(f.alice, f.s.embed, "POST", "/api/movies/embed", body); w.Code != 403 {
		t.Fatalf("read-only user: %d", w.Code)
	}
	if w := f.as(f.admin, f.s.embed, "POST", "/api/movies/embed", `{"path":"Open/A.mp4","sub":"Secret/B.mp4"}`); w.Code != 400 {
		t.Fatalf("foreign subtitle: %d", w.Code)
	}
	if err := f.s.Acc.Set(f.alice, []access.Grant{{Path: "Open", Write: true}}); err != nil {
		t.Fatal(err)
	}
	if w := f.as(f.alice, f.s.embed, "POST", "/api/movies/embed", body); w.Code != 202 {
		t.Fatalf("writer: %d %s", w.Code, w.Body)
	}
}
