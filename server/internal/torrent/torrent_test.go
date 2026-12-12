package torrent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParse(t *testing.T) {
	h, n, err := Parse([]byte("magnet:?xt=urn:btih:dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c&dn=Big+Buck+Bunny"))
	if err != nil || h != "dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c" || n != "Big Buck Bunny" {
		t.Fatalf("%s %s %v", h, n, err)
	}
	if _, _, err := Parse([]byte("hello")); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestHasVideo(t *testing.T) {
	d := t.TempDir()
	write := func(rel string) string {
		p := filepath.Join(d, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("movie/Film.2026.MKV")
	write("movie/Subs/English.srt")
	write("docs/readme.txt")
	single := write("single.mp4")
	for path, want := range map[string]bool{
		filepath.Join(d, "movie"): true, filepath.Join(d, "docs"): false, single: true, filepath.Join(d, "missing"): false,
	} {
		if got := hasVideo(path); got != want {
			t.Errorf("hasVideo(%s) = %v, want %v", path, got, want)
		}
	}
}

func TestPromoteParts(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "Movie (2024)")
	_ = os.Mkdir(sub, 0o755)
	_ = os.WriteFile(filepath.Join(sub, "movie.mkv.part"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(sub, "keep.srt.part"), []byte("new"), 0o644)
	_ = os.WriteFile(filepath.Join(sub, "keep.srt"), []byte("old"), 0o644)
	if hasVideo(sub) {
		t.Fatal("a .part file must not count as a video")
	}
	promoteParts(sub)
	if !hasVideo(sub) {
		t.Fatal("movie.mkv.part was not promoted")
	}
	if b, _ := os.ReadFile(filepath.Join(sub, "keep.srt")); string(b) != "old" {
		t.Fatal("promotion overwrote an existing file")
	}
}
