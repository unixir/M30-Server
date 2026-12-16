package webui

import (
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
)

// Module scripts (pdf.js's worker) only run when served as JavaScript.
func TestMJSIsJavaScript(t *testing.T) {
	root, _ := fs.Sub(dist, "dist")
	names, _ := fs.Glob(root, "assets/*.mjs")
	if len(names) == 0 {
		t.Skip("web UI not built")
	}
	w := httptest.NewRecorder()
	Handler().ServeHTTP(w, httptest.NewRequest("GET", "/"+names[0], nil))
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("%s served as %q", names[0], ct)
	}
}
