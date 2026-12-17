package career

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Runs only where the tool was built in and .NET is installed (deploy.sh, the GitHub build).
func toolService(t *testing.T) *Service {
	s := &Service{Dir: t.TempDir(), ToolDir: t.TempDir()}
	if d := os.Getenv("M30_TOOLS_DIR"); d != "" {
		s.ToolDir = d // on the phone: the sandbox user can't read a test's temp folder
	}
	if _, err := s.tool(); err != nil {
		t.Skip(err)
	}
	if _, err := s.CheckCSharp(context.Background(), "var x = 1;"); err != nil {
		t.Skip(err) // no .NET runtime (or no sandbox user) here
	}
	return s
}

func TestCheckCSharp(t *testing.T) {
	s, ctx := toolService(t), context.Background()
	errs, err := s.CheckCSharp(ctx, "public int Sum(int a, int b)\n{\n    var s = a + b\n    return s;\n}")
	if err != nil || len(errs) != 1 || errs[0].Code != "CS1002" || errs[0].Line != 3 {
		t.Errorf("missing semicolon: got %+v, %v", errs, err)
	}
	// Uses types it doesn't define (Order, _db): that alone is not an error.
	if errs, _ = s.CheckCSharp(ctx, "public async Task<Order?> Get(int id) => await _db.Orders.FirstOrDefaultAsync(o => o.Id == id);"); len(errs) != 0 {
		t.Errorf("valid snippet: got %+v", errs)
	}
}

func TestRunCSharp(t *testing.T) {
	s, ctx := toolService(t), context.Background()
	r, err := s.RunCSharp(ctx, "int Sum(int[] a) => a.Sum();\nConsole.WriteLine(Sum([1, 2, 3]));\n\"done\"")
	if err != nil || r.Exit != 0 || strings.ReplaceAll(r.Output, "\r", "") != "6\ndone\n" {
		t.Errorf("run: %+v, %v", r, err)
	}
	if r, _ = s.RunCSharp(ctx, "Console.WriteLine(\"x\")\nvar y = 1;"); len(r.Errors) != 1 || r.Errors[0].Line != 1 {
		t.Errorf("compile error: %+v", r)
	}
	if r, _ = s.RunCSharp(ctx, "int[] a = [];\nConsole.WriteLine(a[3]);"); r.Exit != 1 || !strings.Contains(r.Output, "IndexOutOfRange") {
		t.Errorf("exception: %+v", r)
	}
	runTimeout = 10 * time.Second
	defer func() { runTimeout = runLimit + 15*time.Second }()
	if r, _ = s.RunCSharp(ctx, "while (true) Console.Write(\"spam \");"); !r.TimedOut || !r.Cut {
		t.Errorf("endless loop: timedOut %v cut %v exit %d", r.TimedOut, r.Cut, r.Exit)
	}
}
