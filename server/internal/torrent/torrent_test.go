package torrent

import "testing"

func TestParse(t *testing.T) {
	h, n, err := Parse([]byte("magnet:?xt=urn:btih:dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c&dn=Big+Buck+Bunny"))
	if err != nil || h != "dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c" || n != "Big Buck Bunny" {
		t.Fatalf("%s %s %v", h, n, err)
	}
	if _, _, err := Parse([]byte("hello")); err == nil {
		t.Fatal("garbage accepted")
	}
}
