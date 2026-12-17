package career

import (
	"context"
	"testing"
)

// Runs only where the checker was built in and .NET is installed (deploy.sh, the GitHub build).
func TestCheckCSharp(t *testing.T) {
	s := &Service{Dir: t.TempDir()}
	if _, err := s.checker(); err != nil {
		t.Skip(err)
	}
	ctx := context.Background()
	errs, err := s.CheckCSharp(ctx, "public int Sum(int a, int b)\n{\n    var s = a + b\n    return s;\n}")
	if err != nil {
		t.Skip(err) // no .NET runtime here
	}
	if len(errs) != 1 || errs[0].Code != "CS1002" || errs[0].Line != 3 {
		t.Errorf("missing semicolon: got %+v", errs)
	}
	// Uses types it doesn't define (Order, _db): that alone is not an error.
	errs, _ = s.CheckCSharp(ctx, "public async Task<Order?> Get(int id) => await _db.Orders.FirstOrDefaultAsync(o => o.Id == id);")
	if len(errs) != 0 {
		t.Errorf("valid snippet: got %+v", errs)
	}
}
