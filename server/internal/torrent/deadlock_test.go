package torrent

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	at "github.com/anacrolix/torrent"

	"m30cloud/internal/store"
)

// The DB has one connection. List (Torrents page) and tick (every second) must take the lock and the
// connection in the same order, or they deadlock and every other DB user (logins, FTP) waits forever.
func TestListAndTickDoNotDeadlock(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO torrents(infohash,name,source,status,added) VALUES('h','n',x'00','done',1)`); err != nil {
		t.Fatal(err)
	}
	m := &Manager{DB: db, active: map[int64]*at.Torrent{}, prev: map[int64]int64{}, speed: map[int64]int64{}}
	done := make(chan struct{})
	go func() {
		var wg sync.WaitGroup
		for i := 0; i < 4; i++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				for j := 0; j < 300; j++ {
					m.List()
				}
			}()
			go func() {
				defer wg.Done()
				for j := 0; j < 300; j++ {
					m.tick()
				}
			}()
		}
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("List and tick deadlocked")
	}
}
