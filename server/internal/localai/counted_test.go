package localai

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"m30cloud/internal/usage"
)

func TestCountedRecordsStreamTimings(t *testing.T) {
	usage.Open(filepath.Join(t.TempDir(), "usage.json"))
	defer usage.Open("")
	stream := `data: {"choices":[{"delta":{"content":"hi"}}]}` + "\n\n" + strings.Repeat(`data: {"choices":[{"delta":{"content":"x"}}]}`+"\n\n", 2000) +
		`data: {"choices":[{"delta":{}}],"timings":{"prompt_n":120,"predicted_n":42,"predicted_per_second":9.1}}` + "\n\ndata: [DONE]\n\n"
	c := &counted{ReadCloser: io.NopCloser(strings.NewReader(stream)), model: "us-1"}
	if b, _ := io.ReadAll(c); string(b) != stream {
		t.Fatal("the answer must reach the page unchanged")
	}
	c.Close()
	if got := usage.Day(time.Now().Format(time.DateOnly), "")["us-1"]; got != (usage.Count{Calls: 1, In: 120, Out: 42}) {
		t.Errorf("got %+v", got)
	}
}
