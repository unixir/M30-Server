package photos

import "testing"

func TestParseExifTime(t *testing.T) {
	tm, ok := ParseExifTime("2023:05:01 12:34:56 (2023:05:01 12:34:56, ASCII, 20 components, 20 bytes)\n")
	if !ok || tm.Year() != 2023 || tm.Month() != 5 || tm.Hour() != 12 {
		t.Fatalf("got %v %v", tm, ok)
	}
	for _, bad := range []string{"", "0000:00:00 00:00:00", "garbage"} {
		if _, ok := ParseExifTime(bad); ok {
			t.Fatalf("%q should not parse", bad)
		}
	}
	if Kind("IMG_1.HEIC") != "image" || Kind("a.MOV") != "video" || Kind("x.txt") != "" {
		t.Fatal("Kind wrong")
	}
}
