package activity

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"m30cloud/internal/auth"
)

func TestRegistry(t *testing.T) {
	var r Registry
	on := false
	_ = on
	r.Add("a", "A", "A is done", "/a", true, func() bool { return on })
	r.Add("b", "B", "B is done", "/b", false, func() bool { return true })
	mux := http.NewServeMux()
	r.Routes(mux, func(h http.Handler) http.Handler { return h }) // no login in the test: auth.FromContext sees no user
	get := func(u *auth.User) string {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(auth.WithUser(context.Background(), u), "GET", "/api/activity", nil))
		return rec.Body.String()
	}
	if m := get(&auth.User{}); !strings.Contains(m, `"id":"b","label":"B","done":"B is done","to":"/b","running":true`) || strings.Contains(m, `"id":"a"`) {
		t.Fatalf("member sees %s", m)
	}
	if a := get(&auth.User{Admin: true}); !strings.Contains(a, `"id":"a"`) || !strings.Contains(a, `"running":false`) {
		t.Fatalf("admin sees %s", a)
	}
	if g := get(&auth.User{Guest: true}); g != "[]\n" {
		t.Fatalf("guest sees %q", g)
	}
}
