package media

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToVTT(t *testing.T) {
	got := string(toVTT([]byte("\xef\xbb\xbf1\r\n00:00:01,500 --> 00:00:02,000\r\nHi, there\r\n")))
	want := "WEBVTT\n\n1\n00:00:01.500 --> 00:00:02.000\nHi, there\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := string(toVTT([]byte("1\n00:00:01,000 --> 00:00:02,000\ncaf\xe9\n"))); !strings.Contains(got, "café") {
		t.Fatalf("latin-1 not converted: %q", got)
	}
	if got := string(toVTT([]byte("WEBVTT\n\n00:01.000 --> 00:02.000\nx\n"))); !strings.HasPrefix(got, "WEBVTT") || strings.HasPrefix(got, "WEBVTT\n\nWEBVTT") {
		t.Fatalf("vtt mangled: %q", got)
	}
}

func TestSubsForAndServe(t *testing.T) {
	root := t.TempDir()
	w := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srt := "1\n00:00:01,000 --> 00:00:02,000\nhello\n"
	w("Spider/Spider.2026.mp4", "v")
	w("Spider/Spider.2026.srt", srt)
	w("Spider/Subs/British.eng.srt", srt)
	w("Spider/Subs/English.srt", srt)
	w("Spider/Subs/British (SDH).eng.srt", srt)
	w("Flat One.mkv", "v")
	w("Flat One.en.srt", srt)
	w("Flat Two.mkv", "v")
	w("Flat Two.en.srt", srt)
	s := &Service{Root: root, Secret: []byte("k")}

	subs := s.subsFor(filepath.Join(root, "Spider", "Spider.2026.mp4"))
	if len(subs) != 4 {
		t.Fatalf("torrent folder: %+v", subs)
	}
	def := ""
	for _, x := range subs {
		if x.Default {
			def = x.Label
		}
	}
	if def != "English" {
		t.Fatalf("default = %q, want English (not the SDH one)", def)
	}
	if subs := s.subsFor(filepath.Join(root, "Flat One.mkv")); len(subs) != 1 || subs[0].Label != "en" {
		t.Fatalf("shared folder must only pick its own subs: %+v", subs)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /subtitle/{token}/{path...}", s.subtitle)
	get := func(url string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest("GET", url, nil))
		return rr
	}
	if rr := get(subs[0].URL); rr.Code != 200 || !strings.HasPrefix(rr.Body.String(), "WEBVTT") {
		t.Fatalf("serve: %d %q", rr.Code, rr.Body.String())
	}
	if rr := get("/subtitle/deadbeef/Flat%20One.en.srt"); rr.Code != 404 {
		t.Fatalf("bad token served: %d", rr.Code)
	}
	if rr := get("/subtitle/" + s.Token("Flat One.mkv") + "/Flat%20One.mkv"); rr.Code != 404 {
		t.Fatalf("non-subtitle served: %d", rr.Code)
	}
}

func TestShortLink(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Spider Movie (2026)")
	_ = os.MkdirAll(filepath.Join(dir, "Subs"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "Spider.mp4"), []byte("0123456789"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "Subs", "English.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nhi\n"), 0o644)
	s := &Service{Root: root, Secret: []byte("k")}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v/{code}", s.short)
	code := s.Code("Spider Movie (2026)/Spider.mp4")
	if len(code) != 8 {
		t.Fatalf("code %q", code)
	}
	do := func(url string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("GET", url, nil)
		req.Host = "100.1.2.3:8080"
		mux.ServeHTTP(rr, req)
		return rr
	}
	if rr := do("/v/" + code); rr.Code != 200 || rr.Body.String() != "0123456789" {
		t.Fatalf("short: %d %q", rr.Code, rr.Body.String())
	}
	if do("/v/aaaaaaaa").Code != 404 {
		t.Fatal("unknown code served")
	}
}
