package sandbox

import (
	"context"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A web server started with Start answers through Dial, can't reach anything outside its own network on Linux, and
// is gone after Stop.
func TestApp(t *testing.T) {
	py, err := Python()
	if err != nil {
		t.Skip(err)
	}
	if err := Own(t.TempDir()); err != nil {
		t.Skip(err) // Linux without the sandbox user, e.g. GitHub's runner
	}
	a, err := Start(Opts{Timeout: time.Minute}, py, "-u", "-c", `
import socket, http.server as h
for addr in [("1.1.1.1", 53), ("127.0.0.1", 8080)]:
    try:
        socket.create_connection(addr, timeout=2).close(); print("reached", addr)
    except OSError as e:
        print("blocked", addr)
h.ThreadingHTTPServer(("127.0.0.1", 18765), h.SimpleHTTPRequestHandler).serve_forever()`)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Stop()
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return a.Dial(ctx, "127.0.0.1:18765")
	}}}
	var res *http.Response
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		if res, err = client.Get("http://localhost:18765/"); err == nil {
			break
		}
	}
	if err != nil {
		log, _ := a.Log()
		t.Fatalf("no answer: %v\n%s", err, log)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "Directory listing") {
		t.Errorf("GET: %d %s", res.StatusCode, body)
	}
	log, _ := a.Log()
	if runtime.GOOS == "linux" && strings.Contains(log, "reached") {
		t.Errorf("the app got out of its network:\n%s", log)
	}
	a.Stop()
	if a.Running() {
		t.Error("still running after Stop")
	}
}
