package httpapi

import (
	"embed"
	"io/fs"
	"net/http"
)

// The admin UI ships inside the binary. The brain is meant to be a single static file dropped into
// a compose stack — a deployment that also needs a directory of static assets alongside it is a
// deployment that will eventually be missing them.
//
//go:embed web
var webFS embed.FS

func assets() http.Handler {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		// The directory is embedded at build time, so this cannot fail at run time.
		panic(err)
	}
	return http.FileServer(http.FS(sub))
}
