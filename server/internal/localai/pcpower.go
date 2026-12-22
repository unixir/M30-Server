package localai

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/httpx"
)

// PCPower switches the PC's models on and off from Settings. The phone cannot reach into the PC, so D:\LLM\Helper.bat
// there polls every few seconds: it says what is running and gets the last switch flipped. It only knows the two
// launchers (.bat files) and "stop"; nothing sent from here is run as a command. Each switch is signed with Key, which
// only this server and the PC have, so something else answering in the M30's place can't switch anything.
type PCPower struct {
	Key  []byte
	Now  func() time.Time // nil = time.Now
	mu   sync.Mutex
	want string    // the last switch flipped: a pcModels key, or "" = off
	at   time.Time // when; zero = never
	seen time.Time // the helper's last poll
	run  string    // what it said is running
	up   bool      // and whether that model is loaded and answering
}

// Only one runs at a time: both need the PC's 4 GB graphics card.
var pcModels = map[string]bool{"us1": true, "code": true, "": true}

const (
	pcOffline = 20 * time.Second // no poll for this long = the PC or its helper is off
	pcFresh   = time.Minute      // an older switch is dropped, so a PC that wakes up later doesn't start a model
)

type pcStatus struct {
	Online  bool   `json:"online"`
	Running string `json:"running"` // "us1", "code" or ""
	Ready   bool   `json:"ready"`   // loaded and answering
	Want    string `json:"want"`
	Pending bool   `json:"pending"` // Want has been asked for and hasn't happened yet
}

// PCKey reads the key shared with the PC, creating it the first time.
func PCKey(file string) ([]byte, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		k := make([]byte, 32)
		if _, err := rand.Read(k); err != nil {
			return nil, err
		}
		b = []byte(hex.EncodeToString(k))
		os.MkdirAll(filepath.Dir(file), 0o755)
		if err := os.WriteFile(file, b, 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	k, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err == nil && len(k) != 32 {
		err = errors.New("the PC key must be 32 bytes")
	}
	return k, err
}

// sign returns "<id> <us1|code|off> <HMAC-SHA256 of the first two>". The id is the time in ms: the PC refuses one
// that is old or not newer than the last it obeyed, so a recorded message can't be replayed.
func (p *PCPower) sign(id int64, want string) string {
	if want == "" {
		want = "off"
	}
	msg := fmt.Sprintf("%d %s", id, want)
	h := hmac.New(sha256.New, p.Key)
	h.Write([]byte("m30-pc-switch " + msg))
	return msg + " " + hex.EncodeToString(h.Sum(nil))
}

func (p *PCPower) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *PCPower) status() pcStatus {
	online := p.now().Sub(p.seen) < pcOffline
	s := pcStatus{Online: online, Want: p.want, Pending: online && p.now().Sub(p.at) < pcFresh && p.want != p.run}
	if online {
		s.Running, s.Ready = p.run, p.up
	}
	return s
}

func (p *PCPower) routes(mux *http.ServeMux, admin func(http.Handler) http.Handler) {
	// No login, like the limit: the helper has no session. The worst a stranger on the tailnet can do is show a wrong status.
	mux.HandleFunc("GET /api/localai/pc/poll", func(w http.ResponseWriter, r *http.Request) {
		run := r.URL.Query().Get("running")
		if !pcModels[run] {
			httpx.Error(w, http.StatusBadRequest, "unknown model")
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		p.seen, p.run, p.up = p.now(), run, run != "" && r.URL.Query().Get("ready") == "1"
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if p.now().Sub(p.at) < pcFresh { // an empty answer = nothing to do
			fmt.Fprint(w, p.sign(p.at.UnixMilli(), p.want)+"\r\n") // findstr on the PC needs the \r
		}
	})
	mux.Handle("GET /api/localai/pc", admin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		httpx.JSON(w, http.StatusOK, p.status())
	})))
	mux.Handle("PUT /api/localai/pc", admin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Want *string }
		if !httpx.Read(w, r, &in) {
			return
		}
		if in.Want == nil || !pcModels[*in.Want] {
			httpx.Error(w, http.StatusBadRequest, `send {"want": "us1"}, {"want": "code"} or {"want": ""}`)
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if !p.status().Online {
			httpx.Error(w, http.StatusConflict, "Your PC isn't connected: it is off, or its helper isn't running")
			return
		}
		p.want, p.at = *in.Want, p.now()
		httpx.JSON(w, http.StatusOK, p.status())
	})))
}
