package auth

import (
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

// A fake tailscaled LocalAPI on a unix socket: knows one proxied loopback connection.
func TestPeerKey(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "ts.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip("no unix sockets here:", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/localapi/v0/whois" || r.Header.Get("Sec-Tailscale") != "localapi" {
			http.Error(w, "bad request", 400)
			return
		}
		if r.URL.Query().Get("addr") == "127.0.0.1:5555" {
			_, _ = w.Write([]byte(`{"Node":{"Name":"s24.","Addresses":["100.64.0.7/32","fd7a:115c::1/128"]}}`))
			return
		}
		http.Error(w, "no match for IP:port", 404)
	})}
	go srv.Serve(ln)
	defer srv.Close()
	old := TailscaleSocket
	TailscaleSocket = sock
	defer func() { TailscaleSocket = old }()

	for addr, want := range map[string]string{
		"127.0.0.1:5555":    "100.64.0.7",   // tailnet device behind userspace Tailscale
		"127.0.0.1:6666":    "127.0.0.1",    // local, not from the tailnet
		"192.168.1.50:4000": "192.168.1.50", // direct connection: never looked up
		"garbage":           "garbage",
	} {
		if got := PeerKey(addr); got != want {
			t.Errorf("PeerKey(%q) = %q, want %q", addr, got, want)
		}
	}

	TailscaleSocket = filepath.Join(t.TempDir(), "missing.sock") // tailscaled down
	if got := PeerKey("127.0.0.1:5555"); got != "127.0.0.1" {
		t.Errorf("tailscaled down: got %q, want 127.0.0.1", got)
	}
}
