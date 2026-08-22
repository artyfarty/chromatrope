// Package media serves image bytes to clients on the brain's own URLs.
//
// Two transports, mirroring how metadata is read (see docs/immich-integration.md):
//
//   - **From disk.** As a sidecar, the brain mounts the same volume Immich writes its renditions
//     to, and the database tells it exactly which file to send. No credential exists, no request
//     crosses a network, and a frame keeps working while immich_server restarts.
//   - **Through Immich's HTTP API.** For running the brain somewhere without that volume — a
//     workstation during development, or a deployment that is not a sidecar at all.
//
// Clients talk only to the brain either way: an API key must not sit on a television, and a browser
// <img> tag cannot send the x-api-key header Immich requires anyway. This is also the one place
// where bytes can be normalised — orientation, sizing — off the playback path.
package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"chromatrope/brain/internal/config"
	"chromatrope/brain/internal/immich"
)

// Server resolves an asset id to bytes.
type Server struct {
	src immich.Source

	// root is where Immich's volume is mounted for us; prefix is what its paths start with inside
	// Immich's own container. Mounting at the same path makes the two identical and the rewrite a
	// no-op, which is the arrangement worth aiming for.
	root   string
	prefix string

	// fixOrientation repairs renditions whose pixels are sideways; unknownRotation is the fallback
	// direction for assets whose EXIF tag never recorded one.
	fixOrientation  bool
	unknownRotation rotation
	orientation     orientationStats

	// corrected caches repaired images, since repairing means a decode and a re-encode.
	correctedMu sync.Mutex
	corrected   map[string][]byte

	api *apiFallback
}

// New builds a media server. Either transport may be unconfigured; with neither, requests fail
// with a message saying what to set.
func New(src immich.Source, cfg config.Immich) *Server {
	s := &Server{
		src:             src,
		root:            strings.TrimRight(cfg.MediaRoot, "/"),
		prefix:          strings.TrimRight(cfg.MediaPathPrefix, "/"),
		fixOrientation:  cfg.OrientationFixed(),
		unknownRotation: parseRotation(cfg.UnknownRotation),
		corrected:       map[string][]byte{},
	}
	if cfg.API.BaseURL != "" && cfg.API.APIKey != "" {
		s.api = newAPIFallback(cfg.API)
	}
	return s
}

// Describe reports which transports are available, for the status endpoint.
func (s *Server) Describe() map[string]any {
	return map[string]any{
		"disk":                 s.root != "",
		"api":                  s.api != nil,
		"orientation_checked":  s.orientation.checked.Load(),
		"orientation_repaired": s.orientation.corrected.Load(),
	}
}

// Serve writes a rendition of an asset to the response.
func (s *Server) Serve(w http.ResponseWriter, r *http.Request, assetID string, kind immich.Rendition) {
	if s.root != "" {
		switch err := s.serveFromDisk(w, r, assetID, kind); {
		case err == nil:
			return
		case errors.Is(err, immich.ErrNoRendition), errors.Is(err, os.ErrNotExist):
			// Immich has not generated this rendition yet, or the mount does not have it. Fall
			// through: the API may still be able to produce it.
		default:
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	}

	if s.api != nil {
		s.api.serve(w, r, assetID, kind)
		return
	}

	http.Error(w,
		"no media transport available: mount Immich's volume and set immich.media_root, "+
			"or configure immich.api.base_url and api_key",
		http.StatusServiceUnavailable)
}

func (s *Server) serveFromDisk(w http.ResponseWriter, r *http.Request, assetID string, kind immich.Rendition) error {
	info, err := s.src.RenditionInfo(r.Context(), assetID, kind)
	if err != nil {
		return err
	}

	local, err := s.localPath(info.Path)
	if err != nil {
		return err
	}

	cacheKey := assetID + "/" + string(kind)
	if s.fixOrientation {
		s.correctedMu.Lock()
		fixed, ok := s.corrected[cacheKey]
		s.correctedMu.Unlock()
		if ok {
			write(w, entry{body: fixed, contentType: "image/jpeg"})
			return nil
		}
	}

	f, err := os.Open(local)
	if err != nil {
		return err
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		return err
	}

	if s.fixOrientation {
		fixed, err := correctOrientation(f, info, s.unknownRotation, &s.orientation)
		if err != nil {
			return err
		}
		if fixed != nil {
			s.correctedMu.Lock()
			s.corrected[cacheKey] = fixed
			s.correctedMu.Unlock()
			write(w, entry{body: fixed, contentType: "image/jpeg"})
			return nil
		}
		// Untouched after all — rewind past the header the check consumed.
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}

	// ServeContent gives conditional requests and ranges for free, and streams rather than reading
	// the file into memory — the operating system's page cache is a better image cache than
	// anything worth writing here.
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, filepath.Base(local), stat.ModTime(), f)
	return nil
}

// localPath maps a path recorded by Immich onto our mount, refusing anything that escapes it.
//
// The paths come from our own database read rather than from a request, so traversal is not really
// the threat — but a misconfigured prefix quietly serving files from outside the media volume is,
// and this catches that too.
func (s *Server) localPath(stored string) (string, error) {
	rel := stored
	if s.prefix != "" {
		if !strings.HasPrefix(stored, s.prefix+"/") {
			return "", fmt.Errorf("rendition path %q does not start with immich.media_path_prefix %q", stored, s.prefix)
		}
		rel = strings.TrimPrefix(stored, s.prefix)
	}

	local := filepath.Join(s.root, filepath.Clean("/"+rel))
	if local != s.root && !strings.HasPrefix(local, s.root+string(os.PathSeparator)) {
		return "", fmt.Errorf("rendition path %q escapes the media root", stored)
	}
	return local, nil
}

// apiFallback fetches renditions over Immich's HTTP API and caches them in memory, since each one
// costs a network round-trip through Immich's server.
type apiFallback struct {
	base   string
	key    string
	client *http.Client

	mu    sync.Mutex
	cache map[string]entry
	order []string
	bytes int64
	limit int64
}

type entry struct {
	body        []byte
	contentType string
}

func newAPIFallback(cfg config.API) *apiFallback {
	return &apiFallback{
		base:   strings.TrimRight(cfg.BaseURL, "/"),
		key:    cfg.APIKey,
		client: &http.Client{Timeout: 30 * time.Second},
		cache:  map[string]entry{},
		limit:  128 << 20,
	}
}

func (a *apiFallback) serve(w http.ResponseWriter, r *http.Request, assetID string, kind immich.Rendition) {
	key := assetID + "/" + string(kind)
	if e, ok := a.get(key); ok {
		write(w, e)
		return
	}

	e, err := a.fetch(r.Context(), assetID, kind)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	a.put(key, e)
	write(w, e)
}

func write(w http.ResponseWriter, e entry) {
	w.Header().Set("Content-Type", e.contentType)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write(e.body)
}

func (a *apiFallback) fetch(ctx context.Context, assetID string, kind immich.Rendition) (entry, error) {
	endpoint := fmt.Sprintf("%s/api/assets/%s/thumbnail?size=%s",
		a.base, url.PathEscape(assetID), url.QueryEscape(string(kind)))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return entry{}, fmt.Errorf("build immich request: %w", err)
	}
	req.Header.Set("x-api-key", a.key)
	req.Header.Set("Accept", "image/*")

	resp, err := a.client.Do(req)
	if err != nil {
		return entry{}, fmt.Errorf("fetch from immich: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Worth being specific: a 403 here almost always means the API key lacks asset.view rather
		// than that the asset is gone.
		return entry{}, fmt.Errorf("immich returned %s for asset %s (%s)", resp.Status, assetID, kind)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return entry{}, fmt.Errorf("read image from immich: %w", err)
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/jpeg"
	}
	return entry{body: body, contentType: ct}, nil
}

func (a *apiFallback) get(key string) (entry, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	e, ok := a.cache[key]
	return e, ok
}

// put stores a rendition, evicting oldest-first once the byte budget is exceeded. Insertion order
// rather than access order: a slideshow walks forward and rarely looks back, so recency of use is
// not the signal an LRU assumes it is.
func (a *apiFallback) put(key string, e entry) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.cache[key]; exists {
		return
	}
	a.cache[key] = e
	a.order = append(a.order, key)
	a.bytes += int64(len(e.body))

	for a.bytes > a.limit && len(a.order) > 0 {
		oldest := a.order[0]
		a.order = a.order[1:]
		if old, ok := a.cache[oldest]; ok {
			a.bytes -= int64(len(old.body))
			delete(a.cache, oldest)
		}
	}
}

// Stats reports fallback-cache occupancy for the admin console.
func (s *Server) Stats() (items int, bytes int64) {
	if s.api == nil {
		return 0, 0
	}
	s.api.mu.Lock()
	defer s.api.mu.Unlock()
	return len(s.api.cache), s.api.bytes
}

// ServeStored serves a file Immich generated, given the path Immich recorded for it.
//
// The rendition path is the only way in for anything that is not an asset — a person's face crop
// lives in the same volume but hangs off the person row rather than off an asset. The path still
// goes through localPath, so it cannot escape the media root however it was obtained.
func (s *Server) ServeStored(w http.ResponseWriter, r *http.Request, stored string) {
	if s.root == "" {
		http.Error(w, "no media volume mounted", http.StatusServiceUnavailable)
		return
	}
	local, err := s.localPath(stored)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f, err := os.Open(local)
	if err != nil {
		http.Error(w, "not generated yet", http.StatusNotFound)
		return
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, r, filepath.Base(local), stat.ModTime(), f)
}
