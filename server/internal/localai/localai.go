// Package localai relays the Home AI chat page to the LLM server on the owner's PC (llama.cpp's
// llama-server) over the home Wi-Fi. The phone runs no model itself; it only forwards, behind the app's login.
package localai

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

type Service struct {
	Upstream string // llama-server on the PC, e.g. http://192.168.0.100:8080; empty turns Home AI off
	PC       string // the PC's name, shown on the page
}

func (s *Service) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	if s.Upstream == "" {
		return
	}
	up, err := url.Parse(s.Upstream)
	if err != nil {
		log.Printf("localai: bad upstream %q: %v", s.Upstream, err)
		return
	}
	rp := httputil.NewSingleHostReverseProxy(up)
	rp.FlushInterval = -1 // send each token to the browser as it arrives
	dir := rp.Director
	rp.Director = func(r *http.Request) {
		dir(r)
		r.Header.Del("Cookie") // the PC never sees the app's session
		r.Header.Del("Authorization")
	}
	rp.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		log.Printf("localai: %v", err)
		httpx.Error(w, http.StatusBadGateway, "Your PC's LLM server isn't reachable. Is the PC on and Home AI started?")
	}
	admin := func(h http.Handler) http.Handler {
		return req(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !auth.FromContext(r.Context()).Admin {
				httpx.Error(w, http.StatusForbidden, "admins only")
				return
			}
			h.ServeHTTP(w, r)
		}))
	}
	// Only the endpoints the page needs; llama-server's admin endpoints (slots, props writes) stay unreachable.
	fwd := admin(http.StripPrefix("/api/localai", rp))
	mux.Handle("POST /api/localai/v1/chat/completions", fwd)
	mux.Handle("GET /api/localai/v1/models", fwd)
	mux.Handle("GET /api/localai/health", fwd)
	mux.Handle("GET /api/localai/props", fwd) // read-only: tells the page if the model can see images
	mux.Handle("GET /api/localai/info", admin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"pc": s.PC})
	})))
}
