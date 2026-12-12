package ftpd

import (
	"net"
	"net/textproto"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"m30cloud/internal/access"
	"m30cloud/internal/auth"
	"m30cloud/internal/store"
)

// VLC sends a stored (or default) password first and the one typed in its login dialog second, on the
// same connection. The server must not hang up after the first wrong one.
func TestRetryLoginOnSameConnection(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	h, _ := bcrypt.GenerateFromPassword([]byte("rightpass"), bcrypt.MinCost)
	if _, err := db.Exec(`INSERT INTO users(name,hash,admin,guest,created) VALUES('tv',?,0,1,0)`, string(h)); err != nil {
		t.Fatal(err)
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	root := t.TempDir()
	go (&Driver{Addr: addr, PasvStart: 30100, PasvEnd: 30101, Root: root, Auth: &auth.Service{DB: db},
		Acc: &access.Service{DB: db, Root: root}}).Run()
	var c *textproto.Conn
	for i := 0; i < 50 && c == nil; i++ {
		c, _ = textproto.Dial("tcp", addr)
		time.Sleep(20 * time.Millisecond)
	}
	if c == nil {
		t.Fatal("ftp server did not start")
	}
	defer c.Close()
	expect := func(code int, cmd string) {
		t.Helper()
		if cmd != "" {
			if err := c.PrintfLine("%s", cmd); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := c.ReadResponse(code); err != nil {
			t.Fatalf("%q: %v", cmd, err)
		}
	}
	expect(220, "")
	expect(331, "USER tv")
	expect(530, "PASS wrong1")
	expect(331, "USER tv")
	expect(230, "PASS rightpass")
}
