package httpapi

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"sync"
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
	files := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Embedded files carry no modification time, so they are served without a `Last-Modified` or
		// an `ETag` — and a response with no validator at all is one a client may cache on a guess.
		// A television that guesses wrong keeps running last week's renderer until somebody reboots
		// it, which is a bad way to find out that a deployment did nothing.
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
		w.Header().Set("ETag", `"`+rendererVersion()+`"`)
		files.ServeHTTP(w, r)
	})
}

var (
	versionOnce sync.Once
	version     string
)

// rendererVersion identifies the player a screen is running.
//
// A settings change reaches a television in seconds over the event stream; a change to the renderer
// itself reached it only when somebody power-cycled the thing. So the version travels with the
// events and with every plan, and a screen that notices it has changed reloads itself. Deploying
// the brain is then the whole of deploying the player.
func rendererVersion() string {
	versionOnce.Do(func() {
		sum := sha256.New()
		fs.WalkDir(webFS, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			raw, err := webFS.ReadFile(path)
			if err != nil {
				return err
			}
			sum.Write([]byte(path))
			sum.Write(raw)
			return nil
		})
		version = hex.EncodeToString(sum.Sum(nil))[:12]
	})
	return version
}
