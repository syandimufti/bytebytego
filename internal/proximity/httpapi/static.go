package httpapi

import (
	"embed"
	"io/fs"
	"net/http"
)

// The web UI is embedded so the server stays a single self-contained binary.
//
//go:embed all:web
var webFS embed.FS

// staticHandler serves the embedded web UI rooted at web/ (index.html at "/").
func staticHandler() http.Handler {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err) // unreachable: "web" is embedded above
	}
	return http.FileServerFS(sub)
}
