package media

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"strings"
	"sync/atomic"

	_ "image/png" // some renditions are PNG; registering the decoder costs nothing

	"chromatrope/brain/internal/immich"
)

// A small share of shot-in-portrait photos decode with landscape pixel dimensions: preview
// generation stripped the EXIF orientation tag without rotating the pixels first. The predecessor
// project deferred this, because fixing it on the client meant re-reading EXIF and rotating bitmaps
// in the playback path, with a benchmark needed to prove the common case had not got slower.
//
// Here it is cheap, because the brain already stands between the file and the screen. Immich's own
// metadata says what shape the photo should be; if the file decodes to the transpose of that, the
// pixels are rotated. That is a fact, not a heuristic — and it costs one header read, not a decode,
// for the overwhelming majority of images that are fine.
//
// See docs/portrait-rendering.md.

// rotation says how to bring stored pixels upright.
type rotation int

const (
	rotateNone rotation = iota
	rotateCW
	rotateCCW
)

// orientationStats counts what the fixer did, for the console.
type orientationStats struct {
	checked   atomic.Int64
	corrected atomic.Int64
}

// needsRotation decides whether a rendition's stored pixels are sideways, and which way to turn
// them.
//
// The dimensions decide *whether*: Immich records post-orientation display dimensions, so a
// rendition that decodes transposed is rotated, full stop. The EXIF tag decides *which way* —
// and when it is missing or invalid, which is the case for a large minority of real libraries, the
// configured default applies.
func needsRotation(info immich.RenditionInfo, decodedW, decodedH int, unknown rotation) rotation {
	if info.Width == 0 || info.Height == 0 || decodedW == 0 || decodedH == 0 {
		return rotateNone
	}
	// Square-ish images carry no signal either way.
	if info.Width == info.Height {
		return rotateNone
	}

	assetPortrait := info.Height > info.Width
	decodedPortrait := decodedH > decodedW
	if assetPortrait == decodedPortrait {
		return rotateNone
	}

	switch strings.TrimSpace(info.Orientation) {
	case "6": // rotate 90° clockwise to display
		return rotateCW
	case "8": // rotate 90° counter-clockwise to display
		return rotateCCW
	default:
		// Empty and the invalid "0" dominate this cohort — 13.5k assets in the reference library.
		return unknown
	}
}

// rotate turns an image a quarter turn.
func rotate(src image.Image, dir rotation) image.Image {
	if dir == rotateNone {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, h, w))

	for y := range h {
		for x := range w {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			if dir == rotateCW {
				dst.Set(h-1-y, x, c)
			} else {
				dst.Set(y, w-1-x, c)
			}
		}
	}
	return dst
}

// correctOrientation reads an image, and returns corrected JPEG bytes when the pixels were
// sideways. A nil result means the file is fine and should be streamed untouched — the fast path,
// which pays only for decoding the header.
func correctOrientation(r io.ReadSeeker, info immich.RenditionInfo, unknown rotation, stats *orientationStats) ([]byte, error) {
	stats.checked.Add(1)

	cfg, _, err := image.DecodeConfig(r)
	if err != nil {
		// Not something we can decode — hand it over untouched rather than failing a slot.
		return nil, nil
	}

	dir := needsRotation(info, cfg.Width, cfg.Height, unknown)
	if dir == rotateNone {
		return nil, nil
	}

	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind rendition: %w", err)
	}
	src, _, err := image.Decode(r)
	if err != nil {
		return nil, nil // undecodable after all; serve the original
	}

	upright := rotate(src, dir)

	// Draw onto an opaque canvas: JPEG has no alpha, and a rotated RGBA with a transparent
	// background would otherwise encode as black edges.
	out := image.NewRGBA(upright.Bounds())
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), upright, upright.Bounds().Min, draw.Over)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 90}); err != nil {
		return nil, fmt.Errorf("re-encode rotated rendition: %w", err)
	}
	stats.corrected.Add(1)
	return buf.Bytes(), nil
}

func parseRotation(s string) rotation {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ccw", "counterclockwise", "left":
		return rotateCCW
	case "none", "off":
		return rotateNone
	default:
		return rotateCW
	}
}
