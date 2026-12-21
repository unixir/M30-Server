package stocks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetClaudeToken(t *testing.T) {
	d := t.TempDir()
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "")
	os.WriteFile(filepath.Join(d, ".env"), []byte("MAIL_USER=a\nCLAUDE_CODE_OAUTH_TOKEN=old-old-old-old-old-old\nX=1\n"), 0o600)
	if err := SetClaudeToken(d, "short"); err == nil {
		t.Fatal("short token accepted")
	}
	if err := SetClaudeToken(d, "  sk-ant-oat01-newnewnewnewnewnew\n"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(d, ".env"))
	if s := string(b); strings.Contains(s, "old-old") || !strings.Contains(s, "MAIL_USER=a") || !strings.Contains(s, "X=1") || strings.Count(s, "CLAUDE_CODE_OAUTH_TOKEN=") != 1 {
		t.Fatalf("env: %q", s)
	}
	if _, tok, err := ClaudeCLI(d); err != nil || tok != "sk-ant-oat01-newnewnewnewnewnew" {
		t.Fatal(tok, err)
	}
}
