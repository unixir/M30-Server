package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"m30cloud/internal/access"
	"m30cloud/internal/auth"
	"m30cloud/internal/photos"
	"m30cloud/internal/store"
)

func TestDavGuestOnlyGetsGrantedMovies(t *testing.T) {
	data := t.TempDir()
	movies := filepath.Join(data, "movies")
	_ = os.MkdirAll(filepath.Join(movies, "Open"), 0o755)
	_ = os.MkdirAll(filepath.Join(movies, "Secret"), 0o755)
	_ = os.WriteFile(filepath.Join(movies, "Open", "A.mp4"), []byte("aaa"), 0o644)
	_ = os.WriteFile(filepath.Join(movies, "Secret", "B.mp4"), []byte("bbb"), 0o644)
	db, err := store.Open(filepath.Join(data, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	au := &auth.Service{DB: db, OnUser: nil}
	acc := &access.Service{DB: db, Root: movies}
	hash, _ := bcrypt.GenerateFromPassword([]byte("guest password 1"), bcrypt.MinCost)
	res, err := db.Exec(`INSERT INTO users(name,hash,admin,guest,created) VALUES('g',?,0,1,0)`, string(hash))
	if err != nil {
		t.Fatal(err)
	}
	gid, _ := res.LastInsertId()
	_ = acc.Set(gid, []access.Grant{{Path: "Open"}})
	h := davHandler(data, movies, au, acc, photos.New(db, data))
	get := func(pass, url string) int {
		r := httptest.NewRequest("GET", url, nil)
		r.SetBasicAuth("g", pass)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		return rr.Code
	}
	for _, c := range []struct {
		pass, url string
		want      int
	}{
		{"wrong password!", "/dav/movies/Open/A.mp4", 401},
		{"guest password 1", "/dav/movies/Open/A.mp4", 200},
		{"guest password 1", "/dav/movies/Secret/B.mp4", 404},
		{"guest password 1", "/dav/photos/", 403}, // no Drive/Photos for guests
		{"guest password 1", "/dav/", 403},
	} {
		if got := get(c.pass, c.url); got != c.want {
			t.Errorf("%s: got %d want %d", c.url, got, c.want)
		}
	}
}
