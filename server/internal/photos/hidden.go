package photos

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

const (
	hiddenCookie = "m30_hidden"
	hiddenIdle   = 5 * time.Minute
	maxTries     = 5
	lockout      = 15 * time.Minute
)

// unlocks are the open hidden folders, in memory only: a restart locks them all.
type unlocks struct {
	mu   sync.Mutex
	open map[[32]byte]unlock
}

type unlock struct {
	uid  int64
	last time.Time
}

func (u *unlocks) use(r *http.Request, uid int64, now time.Time) bool {
	c, err := r.Cookie(hiddenCookie)
	if err != nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	k := sha256.Sum256([]byte(c.Value))
	o, ok := u.open[k]
	if !ok || o.uid != uid {
		return false
	}
	if now.Sub(o.last) > hiddenIdle {
		delete(u.open, k)
		return false
	}
	u.open[k] = unlock{uid, now}
	return true
}

func (u *unlocks) add(token string, uid int64, now time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.open == nil {
		u.open = map[[32]byte]unlock{}
	}
	u.open[sha256.Sum256([]byte(token))] = unlock{uid, now}
}

func (u *unlocks) lock(uid int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for k, o := range u.open {
		if o.uid == uid {
			delete(u.open, k)
		}
	}
}

func (s *Service) hiddenRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/photos/hidden/state", req(noStore(func(w http.ResponseWriter, r *http.Request) {
		uid := auth.FromContext(r.Context()).ID
		httpx.JSON(w, 200, map[string]bool{"set": s.hiddenHash(uid) != "", "open": s.unlocks.use(r, uid, time.Now())})
	})))
	mux.Handle("POST /api/photos/hidden/unlock", req(noStore(s.unlockHidden)))
	mux.Handle("POST /api/photos/hidden/password", req(noStore(s.setHiddenPassword)))
	mux.Handle("POST /api/photos/hidden/lock", req(noStore(func(w http.ResponseWriter, r *http.Request) {
		s.unlocks.lock(auth.FromContext(r.Context()).ID)
		w.WriteHeader(http.StatusNoContent)
	})))
}

func (s *Service) needUnlock(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.unlocks.use(r, auth.FromContext(r.Context()).ID, time.Now()) {
			httpx.Error(w, http.StatusLocked, "the hidden folder is locked")
			return
		}
		h(w, r)
	}
}

// attempt counts a try before it looks at the password, so that many at once can't get past the limit.
func (s *Service) attempt(w http.ResponseWriter, uid int64, now time.Time, wrong string, right func() bool) bool {
	s.tryMu.Lock()
	defer s.tryMu.Unlock()
	var tries int
	var until int64
	if _, err := s.DB.Exec(`INSERT OR IGNORE INTO hidden_auth(user_id) VALUES(?)`, uid); failed(w, err) {
		return false
	}
	if failed(w, s.DB.QueryRow(`SELECT tries,until FROM hidden_auth WHERE user_id=?`, uid).Scan(&tries, &until)) {
		return false
	}
	if until > now.Unix() {
		httpx.Error(w, http.StatusTooManyRequests, "too many wrong passwords, try again in 15 minutes")
		return false
	}
	if tries >= maxTries {
		tries = 0
	}
	tries, until = tries+1, 0
	if tries == maxTries {
		until = now.Add(lockout).Unix()
	}
	if _, err := s.DB.Exec(`UPDATE hidden_auth SET tries=?,until=? WHERE user_id=?`, tries, until, uid); failed(w, err) {
		return false
	}
	if !right() {
		if until > 0 {
			wrong += "; that was the fifth try, wait 15 minutes"
		}
		httpx.Error(w, http.StatusForbidden, wrong)
		return false
	}
	_, err := s.DB.Exec(`UPDATE hidden_auth SET tries=0,until=0 WHERE user_id=?`, uid)
	return !failed(w, err)
}

func (s *Service) unlockHidden(w http.ResponseWriter, r *http.Request) {
	var b struct{ Password string }
	if !httpx.Read(w, r, &b) {
		return
	}
	uid, hash := auth.FromContext(r.Context()).ID, ""
	if hash = s.hiddenHash(uid); hash == "" {
		httpx.Error(w, 409, "set a password for the hidden folder first")
		return
	}
	if s.attempt(w, uid, time.Now(), "that isn't the password of the hidden folder", func() bool { return bcrypt.CompareHashAndPassword([]byte(hash), []byte(b.Password)) == nil }) {
		s.openHidden(w, r, uid)
	}
}

// setHiddenPassword sets the first password, or replaces a forgotten one with the help of the account password.
func (s *Service) setHiddenPassword(w http.ResponseWriter, r *http.Request) {
	var b struct{ Account, Password string }
	if !httpx.Read(w, r, &b) {
		return
	}
	if n := utf8.RuneCountInString(b.Password); n < 6 || len(b.Password) > 72 { // bcrypt reads 72 bytes
		httpx.Error(w, 400, "the password must have 6 to 72 characters")
		return
	}
	u := auth.FromContext(r.Context())
	if b.Account != "" && !s.attempt(w, u.ID, time.Now(), "that isn't your account password, the one you log in with",
		func() bool { return s.CheckPassword != nil && s.CheckPassword(u.Name, b.Account) }) {
		return
	}
	h, err := bcrypt.GenerateFromPassword([]byte(b.Password), bcrypt.DefaultCost)
	if failed(w, err) {
		return
	}
	if _, err := s.DB.Exec(`INSERT OR IGNORE INTO hidden_auth(user_id) VALUES(?)`, u.ID); failed(w, err) {
		return
	}
	// Without the account password only a folder that has no password yet gets one: the database decides, not a check before.
	res, err := s.DB.Exec(`UPDATE hidden_auth SET hash=?,tries=0,until=0 WHERE user_id=? AND (hash='' OR ?)`, string(h), u.ID, b.Account != "")
	if failed(w, err) {
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.Error(w, http.StatusForbidden, "the hidden folder already has a password; to change it, enter your account password")
		return
	}
	s.unlocks.lock(u.ID)
	s.openHidden(w, r, u.ID)
}

func (s *Service) openHidden(w http.ResponseWriter, r *http.Request, uid int64) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); failed(w, err) {
		return
	}
	token := hex.EncodeToString(b)
	s.unlocks.add(token, uid, time.Now())
	http.SetCookie(w, &http.Cookie{Name: hiddenCookie, Value: token, Path: "/api/photos/hidden", HttpOnly: true,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteStrictMode})
	w.WriteHeader(http.StatusNoContent)
}
