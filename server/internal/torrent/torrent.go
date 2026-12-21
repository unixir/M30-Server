// Package torrent runs an embedded BitTorrent client with a download queue.
// Lifecycle: queued → downloading → done. A finished torrent is dropped at once (no seeding); if its
// folder holds a video it is moved into movies/, otherwise it stays in incoming/.
package torrent

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	at "github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"golang.org/x/time/rate"

	"m30cloud/internal/httpx"
	"m30cloud/internal/media"
)

type Config struct {
	Incoming   string  // download dir
	Movies     string  // final dir
	MaxActive  int     // concurrent downloads
	MinFreeGB  float64 // pause downloads below this free space
	DownKBps   int     // 0 = unlimited
	UpKBps     int
	ListenPort int
	FreeBytes  func(dir string) (uint64, error)
}

type Manager struct {
	DB  *sql.DB
	Cfg Config

	cl       *at.Client
	mu       sync.Mutex
	active   map[int64]*at.Torrent
	prev     map[int64]int64 // bytes completed at the previous tick, for speed
	speed    map[int64]int64 // bytes/s
	lowSpace bool
}

func (m *Manager) Start() error {
	for _, d := range []string{m.Cfg.Incoming, m.Cfg.Movies} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	c := at.NewDefaultClientConfig()
	c.DataDir = m.Cfg.Incoming
	c.ListenPort = m.Cfg.ListenPort
	c.Seed = false
	if m.Cfg.DownKBps > 0 {
		c.DownloadRateLimiter = rate.NewLimiter(rate.Limit(m.Cfg.DownKBps*1024), 1<<20)
	}
	if m.Cfg.UpKBps > 0 {
		c.UploadRateLimiter = rate.NewLimiter(rate.Limit(m.Cfg.UpKBps*1024), 1<<20)
	}
	cl, err := at.NewClient(c)
	if err != nil {
		return err
	}
	m.cl = cl
	m.active, m.prev, m.speed = map[int64]*at.Torrent{}, map[int64]int64{}, map[int64]int64{}
	// After a restart, anything mid-flight goes back in the queue; existing data is re-verified on add.
	_, _ = m.DB.Exec(`UPDATE torrents SET status='queued' WHERE status IN ('downloading','seeding')`)
	go m.loop()
	return nil
}

func (m *Manager) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/torrents", req(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, m.List())
	})))
	mux.Handle("GET /api/torrents/events", req(http.HandlerFunc(m.events)))
	mux.Handle("POST /api/torrents", req(http.HandlerFunc(m.add)))
	mux.Handle("POST /api/torrents/{id}/{action}", req(http.HandlerFunc(m.action)))
}

// Parse turns a magnet link or .torrent bytes into (infohash, display name).
func Parse(src []byte) (hash, name string, err error) {
	s := strings.TrimSpace(string(src))
	if strings.HasPrefix(s, "magnet:") {
		mg, err := metainfo.ParseMagnetUri(s)
		if err != nil {
			return "", "", fmt.Errorf("invalid magnet link: %w", err)
		}
		name = mg.DisplayName
		if name == "" {
			name = "Fetching metadata…"
		}
		return mg.InfoHash.HexString(), name, nil
	}
	mi, err := metainfo.Load(bytes.NewReader(src))
	if err != nil {
		return "", "", errors.New("not a magnet link or .torrent file")
	}
	info, err := mi.UnmarshalInfo()
	if err != nil {
		return "", "", errors.New("corrupt .torrent file")
	}
	return mi.HashInfoBytes().HexString(), info.BestName(), nil
}

func (m *Manager) add(w http.ResponseWriter, r *http.Request) {
	src, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 10<<20))
	if err != nil {
		httpx.Error(w, 400, "body too large")
		return
	}
	hash, name, err := Parse(src)
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	_, err = m.DB.Exec(`INSERT INTO torrents(infohash,name,source,status,added) VALUES(?,?,?,'queued',?)`,
		hash, name, src, time.Now().Unix())
	if err != nil {
		httpx.Error(w, 409, "this torrent is already in the list")
		return
	}
	go m.tick()
	w.WriteHeader(http.StatusCreated)
}

func (m *Manager) action(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	m.mu.Lock()
	defer m.mu.Unlock()
	var status, name string
	if err := m.DB.QueryRow(`SELECT status,name FROM torrents WHERE id=?`, id).Scan(&status, &name); err != nil {
		httpx.Error(w, 404, "not found")
		return
	}
	switch r.PathValue("action") {
	case "pause":
		m.dropLocked(id)
		_, _ = m.DB.Exec(`UPDATE torrents SET status='paused' WHERE id=? AND status IN ('queued','downloading','seeding')`, id)
	case "resume":
		_, _ = m.DB.Exec(`UPDATE torrents SET status='queued', error='' WHERE id=? AND status IN ('paused','error')`, id)
	case "remove", "remove-data":
		t := m.active[id]
		top := name // set to the real top-level name once metadata arrived
		if t != nil && t.Info() != nil {
			top = t.Info().BestName()
		}
		m.dropLocked(id)
		_, _ = m.DB.Exec(`DELETE FROM torrents WHERE id=?`, id)
		// Only ever delete from incoming/; finished movies live in movies/ and are managed there.
		if r.PathValue("action") == "remove-data" && status != "done" && top != "" {
			if p := filepath.Join(m.Cfg.Incoming, top); filepath.Dir(p) == filepath.Clean(m.Cfg.Incoming) {
				_ = os.RemoveAll(p)
			}
		}
	default:
		httpx.Error(w, 400, "unknown action")
		return
	}
	go m.tick()
	w.WriteHeader(http.StatusNoContent)
}

func (m *Manager) dropLocked(id int64) {
	if t := m.active[id]; t != nil {
		t.Drop()
		delete(m.active, id)
		delete(m.prev, id)
		delete(m.speed, id)
	}
}

type Item struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Status   string  `json:"status"`
	Error    string  `json:"error,omitempty"`
	Size     int64   `json:"size"`
	Done     int64   `json:"done"`
	Progress float64 `json:"progress"`
	Speed    int64   `json:"speed"`
	Uploaded int64   `json:"uploaded"`
	Peers    int     `json:"peers"`
	ETA      int64   `json:"eta"` // seconds, -1 unknown
	Added    int64   `json:"added"`
	LowSpace bool    `json:"lowSpace,omitempty"`
}

// Busy says whether anything is downloading.
func (m *Manager) Busy() bool {
	for _, it := range m.List() {
		if it.Status == "downloading" {
			return true
		}
	}
	return false
}

func (m *Manager) List() []Item {
	// Lock before querying, the same order as tick: the DB has one connection, so the opposite order
	// deadlocked (List held the connection waiting for mu, tick held mu waiting for the connection) and
	// froze every login and FTP session.
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, err := m.DB.Query(`SELECT id,name,status,error,added FROM torrents ORDER BY added DESC`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var it Item
		_ = rows.Scan(&it.ID, &it.Name, &it.Status, &it.Error, &it.Added)
		it.ETA = -1
		if t := m.active[it.ID]; t != nil {
			if t.Info() != nil {
				it.Size, it.Done = t.Length(), t.BytesCompleted()
				if it.Size > 0 {
					it.Progress = float64(it.Done) / float64(it.Size)
				}
			}
			st := t.Stats()
			it.Peers = st.ActivePeers
			it.Uploaded = st.BytesWrittenData.Int64()
			it.Speed = m.speed[it.ID]
			if it.Speed > 0 && it.Size > 0 {
				it.ETA = (it.Size - it.Done) / it.Speed
			}
			it.LowSpace = m.lowSpace && it.Status == "downloading"
		} else if it.Status == "done" {
			it.Progress = 1
		}
		out = append(out, it)
	}
	return out
}

// events pushes the list every second over Server-Sent Events.
func (m *Manager) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		httpx.Error(w, 500, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		b, _ := json.Marshal(m.List())
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return
		}
		fl.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) loop() {
	t := time.NewTicker(time.Second)
	for range t.C {
		m.tick()
	}
}

func (m *Manager) tick() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()

	// Free-space guard.
	if m.Cfg.FreeBytes != nil {
		if free, err := m.Cfg.FreeBytes(m.Cfg.Incoming); err == nil {
			low := float64(free) < m.Cfg.MinFreeGB*(1<<30)
			if low != m.lowSpace {
				m.lowSpace = low
				for _, t := range m.active {
					if low {
						t.DisallowDataDownload()
					} else {
						t.AllowDataDownload()
					}
				}
			}
		}
	}

	rows, err := m.DB.Query(`SELECT id,status,completed,source FROM torrents WHERE status IN ('queued','downloading','seeding') ORDER BY added`)
	if err != nil {
		return
	}
	type row struct {
		id, completed int64
		status        string
		src           []byte
	}
	var list []row
	for rows.Next() {
		var x row
		_ = rows.Scan(&x.id, &x.status, &x.completed, &x.src)
		list = append(list, x)
	}
	rows.Close()

	downloading := 0
	for _, x := range list {
		if x.status == "downloading" {
			downloading++
		}
	}
	for _, x := range list {
		t := m.active[x.id]
		switch x.status {
		case "queued":
			if downloading >= m.Cfg.MaxActive || m.lowSpace {
				continue
			}
			if err := m.startLocked(x.id, x.src); err != nil {
				_, _ = m.DB.Exec(`UPDATE torrents SET status='error', error=? WHERE id=?`, err.Error(), x.id)
				continue
			}
			downloading++
			_, _ = m.DB.Exec(`UPDATE torrents SET status='downloading' WHERE id=?`, x.id)
		case "downloading":
			if t == nil || t.Info() == nil {
				continue
			}
			done := t.BytesCompleted()
			m.speed[x.id] = max(0, done-m.prev[x.id])
			m.prev[x.id] = done
			if t.BytesMissing() == 0 {
				m.finishLocked(x.id, t, now)
			}
		}
	}
}

// finishLocked stops a completed torrent (no seeding) and files it: into movies/ if the download holds
// a video, otherwise it stays in incoming/ and the row says so.
func (m *Manager) finishLocked(id int64, t *at.Torrent, now time.Time) {
	name := t.Info().BestName()
	m.dropLocked(id)
	src := filepath.Join(m.Cfg.Incoming, name)
	note := "no video found; left in incoming/"
	promoteParts(src)
	if hasVideo(src) {
		if err := moveInto(src, m.Cfg.Movies); err != nil {
			log.Printf("torrent: move %s: %v", name, err)
			_, _ = m.DB.Exec(`UPDATE torrents SET status='error', error=? WHERE id=?`, "move failed: "+err.Error(), id)
			return
		}
		note = ""
	}
	_, _ = m.DB.Exec(`UPDATE torrents SET status='done', completed=?, error=? WHERE id=?`, now.Unix(), note, id)
}

// promoteParts renames leftover "<file>.part" files under path to their real names. The storage
// renames them as each file completes, but a torrent dropped right at completion can leave them behind.
func promoteParts(path string) {
	_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".part") {
			dst := strings.TrimSuffix(p, ".part")
			if _, serr := os.Stat(dst); errors.Is(serr, os.ErrNotExist) {
				if rerr := os.Rename(p, dst); rerr != nil {
					log.Printf("torrent: promote %s: %v", p, rerr)
				}
			}
		}
		return nil
	})
}

// hasVideo reports whether path is a video file or a folder containing one.
func hasVideo(path string) bool {
	found := false
	_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && media.IsVideo(d.Name()) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func (m *Manager) startLocked(id int64, src []byte) error {
	var t *at.Torrent
	var err error
	if s := strings.TrimSpace(string(src)); strings.HasPrefix(s, "magnet:") {
		t, err = m.cl.AddMagnet(s)
	} else {
		var mi *metainfo.MetaInfo
		if mi, err = metainfo.Load(bytes.NewReader(src)); err == nil {
			t, err = m.cl.AddTorrent(mi)
		}
	}
	if err != nil {
		return err
	}
	m.active[id] = t
	go func() {
		<-t.GotInfo()
		if t.Info() == nil {
			return // dropped before metadata arrived
		}
		_, _ = m.DB.Exec(`UPDATE torrents SET name=? WHERE id=?`, t.Info().BestName(), id)
		m.mu.Lock()
		if m.lowSpace {
			t.DisallowDataDownload()
		}
		m.mu.Unlock()
		t.DownloadAll()
	}()
	return nil
}

// moveInto moves src into dir, renaming on clash so nothing in the library is overwritten.
func moveInto(src, dir string) error {
	dst := filepath.Join(dir, filepath.Base(src))
	for i := 2; ; i++ {
		if _, err := os.Stat(dst); err != nil {
			break
		}
		dst = filepath.Join(dir, fmt.Sprintf("%s (%d)", filepath.Base(src), i))
	}
	return os.Rename(src, dst)
}

func (m *Manager) Close() {
	if m.cl != nil {
		m.cl.Close()
	}
}
