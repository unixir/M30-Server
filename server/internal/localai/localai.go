// Package localai relays the Home AI chat page to the LLM server on the owner's PC (llama.cpp's
// llama-server) over the home Wi-Fi. The phone runs no model itself; it only forwards, behind the app's login.
package localai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

type Service struct {
	Upstream string    // llama-server on the PC, e.g. http://192.168.0.100:8080; empty turns Home AI off
	PC       string    // the PC's name, shown on the page
	Improve  *Improver // nil = no Improve button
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
	if s.Improve != nil {
		mux.Handle("GET /api/localai/improve", admin(http.HandlerFunc(s.Improve.status)))
		mux.Handle("POST /api/localai/improve", admin(s.Improve.start(s.Upstream)))
	}
	mux.Handle("GET /api/localai/info", admin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"pc": s.PC})
	})))
}

// Model is the name the apps' settings use for UniSense-1, the LLM on the owner's PC.
const Model = "us-1"

// Up says whether UniSense-1 at base is loaded and answering.
func Up(ctx context.Context, base string) bool {
	if base == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/health", nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}

// Ask sends one question to UniSense-1 and returns its answer with the tokens it read and wrote.
// imgs are data: URLs. It has no tools (no web search), so the prompt must hold everything it needs.
// maxTokens caps the answer (0 = no cap).
func Ask(ctx context.Context, base, system, prompt string, imgs []string, maxTokens int) (string, int, int, error) {
	var content any = prompt
	if len(imgs) > 0 {
		parts := []map[string]any{{"type": "text", "text": prompt}}
		for _, u := range imgs {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": u}})
		}
		content = parts
	}
	req := map[string]any{"messages": []map[string]any{{"role": "system", "content": system}, {"role": "user", "content": content}}}
	if maxTokens > 0 {
		req["max_tokens"] = maxTokens
	}
	body, _ := json.Marshal(req)
	hr, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(base, "/")+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", 0, 0, err
	}
	hr.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(hr)
	if err != nil {
		return "", 0, 0, fmt.Errorf("us-1: %v", err)
	}
	defer res.Body.Close()
	var r struct {
		Choices []struct {
			Message struct{ Content string } `json:"message"`
		} `json:"choices"`
		Usage struct {
			In  int `json:"prompt_tokens"`
			Out int `json:"completion_tokens"`
		} `json:"usage"`
		Error struct{ Message string } `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return "", 0, 0, fmt.Errorf("us-1: unreadable answer (HTTP %d)", res.StatusCode)
	}
	if res.StatusCode != 200 || len(r.Choices) == 0 {
		return "", 0, 0, fmt.Errorf("us-1: HTTP %d: %s", res.StatusCode, r.Error.Message)
	}
	return r.Choices[0].Message.Content, r.Usage.In, r.Usage.Out, nil
}
