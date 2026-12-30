// Package localai relays the UniSense-1 chat page to llama.cpp's llama-server: US-1 on the owner's PC (over the
// home Wi-Fi) and US-1 Mini on this phone (loopback). It only forwards, behind the app's admin login.
package localai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
	"m30cloud/internal/usage"
)

type Service struct {
	Upstream string     // llama-server on the PC, e.g. http://192.168.0.100:8080; empty turns Home AI off
	PC       string     // the PC's name, shown on the page
	Mini     string     // US-1 Mini: a small llama-server on this phone (loopback only); empty = none
	MiniKey  string     // its API key: Tailscale hands tailnet traffic to the phone's localhost too
	Power    *MiniPower // nil = no switch in Settings: Mini just runs
	Improve  *Improver  // nil = no Improve button
	Chats    *Chats     // nil = chats stay in each browser
	Limits   *Limits    // nil = no usage limit
	PCPower  *PCPower   // nil = no switches for the PC's models
}

// relay forwards only the endpoints the page needs under prefix; llama-server's admin endpoints (slots,
// props writes) stay unreachable. While off() says so, it answers 409 instead (the page shows "switched off").
func relay(mux *http.ServeMux, admin func(http.Handler) http.Handler, prefix, upstream, key, offline, model string, off func() bool) {
	up, err := url.Parse(upstream)
	if err != nil {
		log.Printf("localai: bad upstream %q: %v", upstream, err)
		return
	}
	rp := httputil.NewSingleHostReverseProxy(up)
	rp.FlushInterval = -1 // send each token to the browser as it arrives
	rp.ModifyResponse = func(res *http.Response) error {
		if res.StatusCode == http.StatusOK && strings.HasSuffix(res.Request.URL.Path, "/chat/completions") {
			res.Body = &counted{ReadCloser: res.Body, model: model}
		}
		return nil
	}
	dir := rp.Director
	rp.Director = func(r *http.Request) {
		dir(r)
		r.Header.Del("Cookie") // the model server never sees the app's session
		r.Header.Del("Authorization")
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
	}
	rp.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		log.Printf("localai: %v", err)
		httpx.Error(w, http.StatusBadGateway, offline)
	}
	strip := http.StripPrefix(prefix, keepAlive(rp, quiet))
	fwd := admin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if off != nil && off() {
			httpx.Error(w, http.StatusConflict, "US-1 Mini is switched off. Turn it on in Settings.")
			return
		}
		strip.ServeHTTP(w, r)
	}))
	mux.Handle("POST "+prefix+"/v1/chat/completions", fwd)
	mux.Handle("GET "+prefix+"/v1/models", fwd)
	mux.Handle("GET "+prefix+"/health", fwd)
	mux.Handle("GET "+prefix+"/props", fwd) // read-only: tells the page if the model can see images
}

func (s *Service) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	if s.Upstream == "" {
		return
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
	relay(mux, admin, "/api/localai", s.Upstream, "", "Your PC's LLM server isn't reachable. Is the PC on and UniSense-1 started?", Model, nil)
	if s.Mini != "" {
		var off func() bool
		if s.Power != nil {
			off = func() bool { return !s.Power.On() }
			s.Power.routes(mux, admin)
		}
		relay(mux, admin, "/api/localai/mini", s.Mini, s.MiniKey, "US-1 Mini isn't running on this phone right now", Model+"-mini", off)
	}
	if s.Chats != nil {
		s.Chats.s = s
		s.Chats.routes(mux, admin)
		s.Chats.runRoutes(mux, admin)
	}
	if s.PCPower != nil {
		s.PCPower.routes(mux, admin)
	}
	if s.Limits != nil {
		s.Limits.routes(mux, admin)
	}
	if s.Improve != nil {
		s.Improve.US1, s.Improve.Mini, s.Improve.MiniKey = s.Upstream, s.Mini, s.MiniKey
		mux.Handle("GET /api/localai/improve", admin(http.HandlerFunc(s.Improve.status)))
		mux.Handle("POST /api/localai/improve", admin(s.Improve.start()))
		mux.Handle("DELETE /api/localai/improve", admin(s.Improve.stopSession()))
	}
	mux.Handle("GET /api/localai/info", admin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"pc": s.PC})
	})))
}

// Model is the name the apps' settings use for UniSense-1, the LLM on the owner's PC.
const Model = "us-1"

// MiniModel is the name the apps' settings use for US-1 Mini, the small LLM on this phone.
const MiniModel = Model + "-mini"

// Endpoint is one local model server: US-1 on the PC (Name Model) or US-1 Mini on this phone (Name MiniModel, with a key).
type Endpoint struct{ Name, Base, Key string }

// Pick returns the endpoint an app setting ("us-1" or "us-1-mini") names. ok is false for anything else.
func Pick(name, us1, mini, miniKey string) (Endpoint, bool) {
	switch name {
	case Model:
		return Endpoint{Model, us1, ""}, true
	case MiniModel:
		return Endpoint{MiniModel, mini, miniKey}, true
	}
	return Endpoint{}, false
}

// Suffix ends the names of this model's own files (its learned instructions, its work log): "" for US-1.
func (e Endpoint) Suffix() string {
	if e.Name == MiniModel {
		return "-mini"
	}
	return ""
}

func (e Endpoint) Up(ctx context.Context) bool { return upWith(ctx, e.Base, e.Key) }

// Up says whether UniSense-1 at base is loaded and answering.
func Up(ctx context.Context, base string) bool { return upWith(ctx, base, "") }

func upWith(ctx context.Context, base, key string) bool {
	if base == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/health", nil)
	if err != nil {
		return false
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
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
	return Endpoint{Model, base, ""}.Ask(ctx, system, prompt, imgs, maxTokens)
}

// Ask is Ask on this endpoint; the tokens are counted under its model name.
func (e Endpoint) Ask(ctx context.Context, system, prompt string, imgs []string, maxTokens int) (string, int, int, error) {
	base := e.Base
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
	if e.Name == MiniModel { // a 2B model at ~3 tokens/s can think for an hour and write nothing
		req["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
		// Measured on the phone 2026-12-29: strong penalties (1.5 / 1.1) made it avoid right words; DRY stops loops without that.
		req["temperature"], req["top_p"], req["top_k"], req["presence_penalty"], req["dry_multiplier"] = 0.3, 0.8, 20, 0.3, 0.5
		if maxTokens == 0 {
			req["max_tokens"] = 2000
		}
	}
	body, _ := json.Marshal(req)
	hr, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(base, "/")+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", 0, 0, err
	}
	hr.Header.Set("Content-Type", "application/json")
	if e.Key != "" {
		hr.Header.Set("Authorization", "Bearer "+e.Key)
	}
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
	usage.Add(e.Name, r.Usage.In, r.Usage.Out)
	return r.Choices[0].Message.Content, r.Usage.In, r.Usage.Out, nil
}

// counted passes a chat answer to the page unchanged and, when it is closed, records the tokens llama-server
// reported in its last "timings" (streamed answers send them in the final event).
type counted struct {
	io.ReadCloser
	model string
	tail  []byte // the last few KB read
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	if c.tail = append(c.tail, p[:n]...); len(c.tail) > 16<<10 {
		c.tail = c.tail[len(c.tail)-8<<10:]
	}
	return n, err
}

func (c *counted) Close() error {
	if i := bytes.LastIndex(c.tail, []byte(`"timings":`)); i >= 0 {
		var t struct {
			In  int `json:"prompt_n"`
			Out int `json:"predicted_n"`
		}
		if json.NewDecoder(bytes.NewReader(c.tail[i+len(`"timings":`):])).Decode(&t) == nil {
			usage.Add(c.model, t.In, t.Out)
		}
	}
	return c.ReadCloser.Close()
}
