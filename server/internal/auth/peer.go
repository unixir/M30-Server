package auth

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TailscaleSocket is tailscaled's LocalAPI socket, used to name the device behind a loopback connection.
var TailscaleSocket = "/run/tailscale/tailscaled.sock"

var whoisClient = &http.Client{
	Timeout: 2 * time.Second,
	Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", TailscaleSocket)
	}},
}

// PeerKey names who is on the other end of a connection ("ip:port"), for the login limiter.
// Behind Tailscale's userspace networking every tailnet device arrives from 127.0.0.1, so one device's
// wrong passwords would lock out all of them; tailscaled knows the real device for each proxied connection.
func PeerKey(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() || TailscaleSocket == "" {
		return host
	}
	if peer := tailscaleWhois(remoteAddr); peer != "" {
		return peer
	}
	return host // not a tailnet connection (adb, ssh tunnel) or tailscaled is down
}

func tailscaleWhois(addr string) string {
	req, _ := http.NewRequest("GET", "http://local-tailscaled.sock/localapi/v0/whois?addr="+url.QueryEscape(addr), nil)
	req.Header.Set("Sec-Tailscale", "localapi")
	resp, err := whoisClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var w struct{ Node struct{ Addresses []string } }
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&w) != nil || len(w.Node.Addresses) == 0 {
		return ""
	}
	return strings.Split(w.Node.Addresses[0], "/")[0] // "100.64.0.7/32" -> device IP
}
