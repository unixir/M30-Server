// Package auth handles accounts, cookie sessions for the web UI and Basic auth for WebDAV/FTP.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"m30cloud/internal/httpx"
)

const (
	cookieName = "m30s"
	sessionTTL = 30 * 24 * time.Hour
)

var (
	validName    = regexp.MustCompile(`^[a-z0-9_-]{2,32}$`)
	dummyHash, _ = bcrypt.GenerateFromPassword([]byte("timing-equaliser"), bcrypt.DefaultCost)
)

type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Admin bool   `json:"admin"`
	Guest bool   `json:"guest"` // read-only account: no Drive/Photos/WebDAV home, only the movies an admin grants
}

type ctxKey struct{}

// FromContext returns the user Require put on the request.
func FromContext(ctx context.Context) *User { u, _ := ctx.Value(ctxKey{}).(*User); return u }

// WithUser attaches u to ctx (what Require does after authenticating).
func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

type Service struct {
	DB      *sql.DB
	OnUser  func(name string) // called after a user is created (to make their folders)
	limiter limiter
	mu      sync.Mutex
	basic   map[string]basicEntry // sha256(user:pass) -> cached result; bcrypt per WebDAV request is too slow on this CPU
}

type basicEntry struct {
	user    *User
	expires time.Time
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/state", s.state)
	mux.HandleFunc("POST /api/auth/setup", s.setup)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.Handle("POST /api/auth/password", s.Require(http.HandlerFunc(s.password)))
	mux.Handle("GET /api/users", s.Require(s.adminOnly(s.listUsers)))
	mux.Handle("POST /api/users", s.Require(s.adminOnly(s.createUser)))
	mux.Handle("DELETE /api/users/{id}", s.Require(s.adminOnly(s.deleteUser)))
}

func (s *Service) userCount() int {
	var n int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n
}

func (s *Service) state(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, 200, map[string]any{"setupNeeded": s.userCount() == 0, "user": s.sessionUser(r)})
}

type credentials struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (s *Service) setup(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !httpx.Read(w, r, &c) {
		return
	}
	if s.userCount() != 0 {
		httpx.Error(w, http.StatusConflict, "already set up")
		return
	}
	u, err := s.create(c.Name, c.Password, true, false)
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	s.startSession(w, r, u)
	httpx.JSON(w, 200, u)
}

func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.limiter.allow(ip) {
		httpx.Error(w, http.StatusTooManyRequests, "too many attempts, try again in 15 minutes")
		return
	}
	var c credentials
	if !httpx.Read(w, r, &c) {
		return
	}
	u := s.verify(c.Name, c.Password)
	if u == nil {
		s.limiter.fail(ip)
		log.Printf("auth: web login failed for %q from %s", c.Name, ip)
		httpx.Error(w, http.StatusUnauthorized, "wrong username or password")
		return
	}
	s.limiter.reset(ip)
	s.startSession(w, r, u)
	httpx.JSON(w, 200, u)
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		_, _ = s.DB.Exec(`DELETE FROM sessions WHERE token_hash=?`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) password(w http.ResponseWriter, r *http.Request) {
	u := FromContext(r.Context())
	var body struct{ Old, New string }
	if !httpx.Read(w, r, &body) {
		return
	}
	if s.verify(u.Name, body.Old) == nil {
		httpx.Error(w, 403, "current password is wrong")
		return
	}
	if len(body.New) < 10 {
		httpx.Error(w, 400, "password must be at least 10 characters")
		return
	}
	h, _ := bcrypt.GenerateFromPassword([]byte(body.New), bcrypt.DefaultCost)
	_, _ = s.DB.Exec(`UPDATE users SET hash=? WHERE id=?`, string(h), u.ID)
	_, _ = s.DB.Exec(`DELETE FROM sessions WHERE user_id=?`, u.ID)
	s.flushBasic()
	s.startSession(w, r, u)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) listUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(`SELECT id,name,admin,guest FROM users ORDER BY id`)
	if err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	defer rows.Close()
	users := []User{}
	for rows.Next() {
		var u User
		_ = rows.Scan(&u.ID, &u.Name, &u.Admin, &u.Guest)
		users = append(users, u)
	}
	httpx.JSON(w, 200, users)
}

func (s *Service) createUser(w http.ResponseWriter, r *http.Request) {
	var c struct {
		credentials
		Admin bool `json:"admin"`
		Guest bool `json:"guest"`
	}
	if !httpx.Read(w, r, &c) {
		return
	}
	u, err := s.create(c.Name, c.Password, c.Admin && !c.Guest, c.Guest)
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	httpx.JSON(w, 201, u)
}

func (s *Service) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if id == FromContext(r.Context()).ID {
		httpx.Error(w, 400, "you cannot delete yourself")
		return
	}
	// Files on disk are kept on purpose: deleting an account must never destroy photos.
	_, _ = s.DB.Exec(`DELETE FROM users WHERE id=?`, id)
	s.flushBasic()
	w.WriteHeader(http.StatusNoContent)
}

type httpErr string

func (e httpErr) Error() string { return string(e) }

func (s *Service) create(name, password string, admin, guest bool) (*User, error) {
	if !validName.MatchString(name) {
		return nil, httpErr("username: 2-32 chars, lowercase letters, digits, - or _")
	}
	if len(password) < 10 {
		return nil, httpErr("password must be at least 10 characters")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	res, err := s.DB.Exec(`INSERT INTO users(name,hash,admin,guest,created) VALUES(?,?,?,?,?)`, name, string(h), admin, guest, time.Now().Unix())
	if err != nil {
		return nil, httpErr("username already taken")
	}
	id, _ := res.LastInsertId()
	if s.OnUser != nil {
		s.OnUser(name)
	}
	return &User{ID: id, Name: name, Admin: admin, Guest: guest}, nil
}

func (s *Service) verify(name, password string) *User {
	var u User
	var hash string
	err := s.DB.QueryRow(`SELECT id,name,admin,guest,hash FROM users WHERE name=?`, name).Scan(&u.ID, &u.Name, &u.Admin, &u.Guest, &hash)
	if err != nil {
		// Still run bcrypt so response time doesn't reveal which usernames exist.
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return nil
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil
	}
	return &u
}

// CheckPassword reports whether password is the account's own.
func (s *Service) CheckPassword(name, password string) bool { return s.verify(name, password) != nil }

// Basic authenticates HTTP Basic credentials (WebDAV clients) with a short in-memory cache.
func (s *Service) Basic(name, password string) *User {
	key := hashToken(name + "\x00" + password)
	s.mu.Lock()
	if e, ok := s.basic[key]; ok && time.Now().Before(e.expires) {
		s.mu.Unlock()
		return e.user
	}
	s.mu.Unlock()
	u := s.verify(name, password)
	if u != nil {
		s.mu.Lock()
		if s.basic == nil {
			s.basic = map[string]basicEntry{}
		}
		s.basic[key] = basicEntry{u, time.Now().Add(10 * time.Minute)}
		s.mu.Unlock()
	}
	return u
}

// BasicLimited is Basic plus the login rate limiter, for WebDAV/FTP which face the network.
func (s *Service) BasicLimited(ip, name, password string) *User {
	if !s.limiter.allow(ip) {
		return nil
	}
	u := s.Basic(name, password)
	if u == nil {
		s.limiter.fail(ip)
	}
	return u
}

func (s *Service) flushBasic() { s.mu.Lock(); s.basic = nil; s.mu.Unlock() }

func (s *Service) startSession(w http.ResponseWriter, r *http.Request, u *User) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)
	_, _ = s.DB.Exec(`DELETE FROM sessions WHERE expires<?`, time.Now().Unix())
	_, _ = s.DB.Exec(`INSERT INTO sessions(token_hash,user_id,expires) VALUES(?,?,?)`,
		hashToken(token), u.ID, time.Now().Add(sessionTTL).Unix())
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/", HttpOnly: true,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds()),
	})
}

func (s *Service) sessionUser(r *http.Request) *User {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil
	}
	var u User
	err = s.DB.QueryRow(`SELECT u.id,u.name,u.admin,u.guest FROM sessions s JOIN users u ON u.id=s.user_id
		WHERE s.token_hash=? AND s.expires>?`, hashToken(c.Value), time.Now().Unix()).Scan(&u.ID, &u.Name, &u.Admin, &u.Guest)
	if err != nil {
		return nil
	}
	return &u
}

// UserByID loads an account (nil if it was deleted); signed links use it so a deleted user's links die.
func (s *Service) UserByID(id int64) *User {
	var u User
	if s.DB.QueryRow(`SELECT id,name,admin,guest FROM users WHERE id=?`, id).Scan(&u.ID, &u.Name, &u.Admin, &u.Guest) != nil {
		return nil
	}
	return &u
}

// NoGuest rejects guest accounts (Drive, Photos, torrents, system info).
func NoGuest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := FromContext(r.Context()); u != nil && u.Guest {
			httpx.Error(w, http.StatusForbidden, "not available to guest accounts")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Require rejects requests without a valid session and, for state-changing methods,
// requests not coming from our own origin (CSRF defence on top of SameSite=Strict).
func (s *Service) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := s.sessionUser(r)
		if u == nil {
			httpx.Error(w, http.StatusUnauthorized, "not logged in")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !SameOrigin(r) {
			httpx.Error(w, http.StatusForbidden, "cross-origin request blocked")
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), u)))
	})
}

func (s *Service) adminOnly(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !FromContext(r.Context()).Admin {
			httpx.Error(w, http.StatusForbidden, "admins only")
			return
		}
		h(w, r)
	})
}

// SameOrigin reports whether a request came from a page served by this host.
func SameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "":
	default:
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true // non-browser client (curl, apps); cookies are SameSite=Strict anyway
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

func hashToken(t string) string { h := sha256.Sum256([]byte(t)); return hex.EncodeToString(h[:]) }

func clientIP(r *http.Request) string { return PeerKey(r.RemoteAddr) }

// ClientIP is exported for the WebDAV handler.
func ClientIP(r *http.Request) string { return clientIP(r) }

// limiter allows 10 failed attempts per IP per 15 minutes.
type limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

const (
	maxFails   = 10
	failWindow = 15 * time.Minute
)

func (l *limiter) recent(ip string) []time.Time {
	cut := time.Now().Add(-failWindow)
	var keep []time.Time
	for _, t := range l.hits[ip] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(l.hits, ip)
	} else {
		l.hits[ip] = keep
	}
	return keep
}

func (l *limiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string][]time.Time{}
	}
	return len(l.recent(ip)) < maxFails
}

func (l *limiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string][]time.Time{}
	}
	l.hits[ip] = append(l.recent(ip), time.Now())
}

func (l *limiter) reset(ip string) { l.mu.Lock(); delete(l.hits, ip); l.mu.Unlock() }
