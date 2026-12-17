package stocks

import (
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"m30cloud/internal/store"
)

// TestMain lets this test binary stand in for the claude CLI: with FAKE_CLAUDE set it reads the prompt and answers
// like `claude -p --output-format json` would ("fail" in the prompt makes it fail).
func TestMain(m *testing.M) {
	if mode := os.Getenv("FAKE_CLAUDE"); mode != "" {
		in, _ := io.ReadAll(os.Stdin)
		time.Sleep(300 * time.Millisecond) // long enough to ask a second question meanwhile
		if strings.Contains(string(in), "fail") {
			os.Stderr.WriteString("boom")
			os.Exit(1)
		}
		os.Stdout.WriteString(`{"type":"result","result":"Hold.","usage":{"input_tokens":10,"output_tokens":2}}` + "\n")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestChatAnswersInBackground(t *testing.T) {
	exe, _ := os.Executable()
	t.Setenv("FAKE_CLAUDE", "1")
	t.Setenv("CLAUDE_BIN", exe)
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "test")
	dir := t.TempDir()
	db, _ := store.Open(filepath.Join(dir, "t.db"))
	defer db.Close()
	s := &Service{DB: db, Work: filepath.Join(dir, "work")}
	ask := func(body string) int {
		rr := httptest.NewRecorder()
		s.chat(rr, httptest.NewRequest("POST", "/api/stocks/ask", strings.NewReader(body)))
		return rr.Code
	}
	wait := func() {
		for i := 0; i < 500; i++ {
			s.mu.Lock()
			a := s.asking
			s.mu.Unlock()
			if a == "" {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("still answering")
	}
	if c := ask(`{"q":"should I hold?"}`); c != 202 {
		t.Fatalf("ask: %d", c)
	}
	if c := ask(`{"q":"another"}`); c != 409 {
		t.Fatalf("second question while answering: %d", c)
	}
	wait()
	if c := ask(`{"q":"please fail"}`); c != 202 {
		t.Fatalf("ask: %d", c)
	}
	wait()
	h := s.chats()
	if len(h) != 2 || h[0].A != "Hold." || h[0].Error != "" || h[1].A != "" || !strings.Contains(h[1].Error, "boom") {
		t.Fatalf("history %+v", h)
	}
}
