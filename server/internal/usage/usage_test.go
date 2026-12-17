package usage

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAddAndDay(t *testing.T) {
	dir := t.TempDir()
	Open(filepath.Join(dir, "usage.json"))
	defer Open("")
	Add("claude-sonnet-5-5", 100, 20)
	Add("claude-sonnet-5-5", 50, 5)
	Add("us-1", 10, 3)
	Add("us-1", 0, 0) // failed call: not counted
	today := time.Now().Format(time.DateOnly)
	jh := `{"` + today + `":{"calls":2,"input":300,"output":40,"sonnetCalls":1},"2000-01-01":{"calls":9,"input":9,"output":9}}`
	if err := os.WriteFile(filepath.Join(dir, "usage.json.jh"), []byte(jh), 0o644); err != nil {
		t.Fatal(err)
	}
	jhDir := filepath.Join(dir, "jh")
	_ = os.Mkdir(jhDir, 0o755)
	_ = os.Rename(filepath.Join(dir, "usage.json.jh"), filepath.Join(jhDir, "usage.json"))
	m := Day(today, jhDir)
	if c := m["claude-sonnet-5-5"]; c != (Count{2, 150, 25}) {
		t.Errorf("sonnet = %+v", c)
	}
	if c := m["us-1"]; c != (Count{1, 10, 3}) {
		t.Errorf("us-1 = %+v", c)
	}
	if c := m["job-hunter"]; c != (Count{2, 300, 40}) {
		t.Errorf("job hunter = %+v", c)
	}
	if len(Day("1999-01-01", "")) != 0 {
		t.Error("an empty day should have no rows")
	}
}
