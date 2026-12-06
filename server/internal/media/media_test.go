package media

import "testing"

func TestPrettyNameAndToken(t *testing.T) {
	cases := map[string]string{
		"The.Matrix.1999.1080p.BluRay.x264.mkv": "The Matrix 1999",
		"Big_Buck_Bunny_720p.mp4":               "Big Buck Bunny",
		"Home Video.mp4":                        "Home Video",
		"2012.2009.720p.mkv":                    "2012 2009",
	}
	for in, want := range cases {
		if got := prettyName(in); got != want {
			t.Errorf("prettyName(%q)=%q want %q", in, got, want)
		}
	}
	s := &Service{Secret: []byte("k")}
	if s.Token("a.mkv") == s.Token("b.mkv") || len(s.Token("a.mkv")) != 32 {
		t.Fatal("tokens must differ per file")
	}
	if escapePath("dir/My Movie.mkv") != "dir/My%20Movie.mkv" {
		t.Fatal(escapePath("dir/My Movie.mkv"))
	}
}
