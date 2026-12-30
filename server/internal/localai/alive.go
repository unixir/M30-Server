package localai

import (
	"bytes"
	"net/http"
	"strings"
	"sync"
	"time"
)

const quiet = 15 * time.Second

// keepAlive sends a sign of life while a streamed answer is quiet: the model may be busy with another question,
// read a long one, or be paused because the PC is hot. Without it phones and networks drop the connection after
// about a minute. Lines that start with ":" are comments in an event stream; the page skips them.
func keepAlive(h http.Handler, every time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			h.ServeHTTP(w, r)
			return
		}
		a := &alive{w: w, header: http.Header{}, last: time.Now(), lineEnd: true}
		stop, stopped := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(stopped)
			t := time.NewTicker(every)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					a.comment(every)
				}
			}
		}()
		defer func() { // also when the proxy gives up with a panic; nothing may write after this handler
			close(stop)
			<-stopped
		}()
		h.ServeHTTP(a, r)
	})
}

type alive struct {
	w       http.ResponseWriter
	header  http.Header // the answer's own, copied when it starts, so that both sides never touch one map
	mu      sync.Mutex
	last    time.Time
	started bool // the answer has begun, by a comment or by itself
	early   bool // by a comment: its status is 200 for good, a later error has to go into the stream
	failed  bool
	lineEnd bool // a comment may only stand between two lines
}

func (a *alive) comment(every time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.lineEnd || a.failed || time.Since(a.last) < every {
		return
	}
	if !a.started {
		a.started, a.early = true, true
		a.w.Header().Set("Content-Type", "text/event-stream")
		a.w.Header().Set("Cache-Control", "no-store")
		a.w.WriteHeader(http.StatusOK)
	}
	_, _ = a.w.Write([]byte(":\n\n"))
	_ = http.NewResponseController(a.w).Flush()
}

func (a *alive) Header() http.Header { return a.header }

func (a *alive) WriteHeader(status int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.start(status)
}

func (a *alive) start(status int) {
	if a.early {
		a.failed = a.failed || status >= 400
		return
	}
	if a.started {
		return
	}
	for k, v := range a.header {
		a.w.Header()[k] = v
	}
	a.started = status >= 200
	a.failed = status >= 400
	a.w.WriteHeader(status)
}

func (a *alive) Write(b []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.start(http.StatusOK)
	a.last = time.Now()
	if a.early && a.failed { // {"error": ...} as an event, which the page shows like any other error
		_, err := a.w.Write(append(append([]byte("data: "), bytes.TrimSpace(b)...), "\n\n"...))
		return len(b), err
	}
	if len(b) > 0 {
		a.lineEnd = b[len(b)-1] == '\n'
	}
	return a.w.Write(b)
}

func (a *alive) Flush() {
	a.mu.Lock()
	defer a.mu.Unlock()
	_ = http.NewResponseController(a.w).Flush()
}
