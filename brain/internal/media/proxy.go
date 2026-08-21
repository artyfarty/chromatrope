// Package media serves image bytes to clients on the brain's own URLs.
//
// Two reasons it exists rather than pointing clients straight at Immich. First, credentials: an
// Immich API key must not live on a television in a living room, and a browser <img> tag cannot
// send the x-api-key header Immich requires anyway. Second, it is the one place where bytes can be
// normalised — orientation, sizing, precomputed render hints — off the playback path.
package media

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"chromatrope/brain/internal/config"
)

// Size names the rendition to serve. Immich generates these; we never resize ourselves.
type Size string

const (
	SizeThumbnail Size = "thumbnail" // small, for the admin UI's grids
	SizePreview   Size = "preview"   // display-sized, what a 1080p frame actually shows
)

// Proxy fetches and caches Immich renditions.
type Proxy struct {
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

// New builds a proxy from the Immich API settings. It is usable with no API key configured — it
// simply reports that it is not configured, so the admin UI can fall back to thumbhash placeholders
// instead of showing broken images.
func New(cfg config.API) *Proxy {
	return &Proxy{
		base:   strings.TrimRight(cfg.BaseURL, "/"),
		key:    cfg.APIKey,
		client: &http.Client{Timeout: 30 * time.Second},
		cache:  map[string]entry{},
		limit:  128 << 20,
	}
}

// Configured reports whether the proxy can actually fetch anything.
func (p *Proxy) Configured() bool { return p.base != "" && p.key != "" }

// Serve writes a rendition to the response.
func (p *Proxy) Serve(w http.ResponseWriter, r *http.Request, assetID string, size Size) {
	if !p.Configured() {
		http.Error(w, "immich api is not configured: set immich.api.base_url and api_key", http.StatusServiceUnavailable)
		return
	}

	key := assetID + "/" + string(size)
	if e, ok := p.get(key); ok {
		writeImage(w, e)
		return
	}

	e, err := p.fetch(r.Context(), assetID, size)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	p.put(key, e)
	writeImage(w, e)
}

func writeImage(w http.ResponseWriter, e entry) {
	w.Header().Set("Content-Type", e.contentType)
	// Renditions are immutable for a given asset: Immich regenerates under a new asset otherwise.
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write(e.body)
}

func (p *Proxy) fetch(ctx context.Context, assetID string, size Size) (entry, error) {
	endpoint := fmt.Sprintf("%s/api/assets/%s/thumbnail?size=%s",
		p.base, url.PathEscape(assetID), url.QueryEscape(string(size)))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return entry{}, fmt.Errorf("build immich request: %w", err)
	}
	req.Header.Set("x-api-key", p.key)
	req.Header.Set("Accept", "image/*")

	resp, err := p.client.Do(req)
	if err != nil {
		return entry{}, fmt.Errorf("fetch from immich: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Worth being specific: a 403 here almost always means the API key is missing the
		// asset.view permission rather than that the asset is gone.
		return entry{}, fmt.Errorf("immich returned %s for asset %s (%s)", resp.Status, assetID, size)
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

func (p *Proxy) get(key string) (entry, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.cache[key]
	return e, ok
}

// put stores a rendition, evicting oldest-first once the byte budget is exceeded. Insertion order
// rather than access order: a slideshow walks forward and rarely looks back, so recency of use is
// not the signal an LRU assumes it is.
func (p *Proxy) put(key string, e entry) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.cache[key]; exists {
		return
	}
	p.cache[key] = e
	p.order = append(p.order, key)
	p.bytes += int64(len(e.body))

	for p.bytes > p.limit && len(p.order) > 0 {
		oldest := p.order[0]
		p.order = p.order[1:]
		if old, ok := p.cache[oldest]; ok {
			p.bytes -= int64(len(old.body))
			delete(p.cache, oldest)
		}
	}
}

// Stats reports cache occupancy for the admin UI.
func (p *Proxy) Stats() (items int, bytes int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.cache), p.bytes
}
