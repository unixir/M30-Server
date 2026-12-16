// Package webui serves the React build embedded in the binary, falling back to index.html for SPA routes.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed all:dist
var dist embed.FS

func Handler() http.Handler {
	root, _ := fs.Sub(dist, "dist")
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if _, err := fs.Stat(root, p); p == "" || err != nil {
			index, err := fs.ReadFile(root, "index.html")
			if err != nil {
				http.Error(w, "web UI not built: run `npm run build` in web/", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(index)
			return
		}
		if strings.HasSuffix(p, ".mjs") { // pdf.js's worker; Go's MIME table doesn't always know .mjs and browsers refuse text/plain
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // Vite hashes these names
		}
		files.ServeHTTP(w, r)
	})
}
