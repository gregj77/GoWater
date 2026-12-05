// Package ui embeds the GoWater browser UI into the Go binary.
package ui

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed index.html assets
var embedded embed.FS

// FS returns the embedded UI filesystem. Tests and handlers can use it without
// reaching outside the binary.
func FS() fs.FS {
	return embedded
}

// Handler serves the embedded UI. The UI has no client-side router, so only
// the document root and the assets directory need to be exposed.
func Handler() http.Handler {
	fileServer := http.FileServer(http.FS(embedded))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")

		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=300")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}

		fileServer.ServeHTTP(w, r)
	})
}
