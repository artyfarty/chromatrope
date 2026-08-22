package httpapi

import (
	"time"

	"chromatrope/brain/internal/config"
	"chromatrope/brain/internal/immich"
	"chromatrope/brain/internal/playlist"
	"chromatrope/brain/internal/selection"
)

// The render plan is the contract between the brain and whatever displays it. Keep it explicit and
// versioned: the brain may get cleverer about selection without an APK rebuild only for as long as
// this shape stays stable.
const planVersion = 1

type planResponse struct {
	Version int `json:"version"`
	// Renderer identifies the player this brain serves. A screen that finds it has changed reloads
	// itself, so deploying the brain is the whole of deploying the renderer.
	Renderer string       `json:"renderer"`
	Frame    config.Frame `json:"frame"`
	Slots    []slot       `json:"slots"`
	Diag     diagnostics  `json:"diagnostics"`
}

type slot struct {
	AssetID string `json:"asset_id"`

	// Source is what the frame shows as a label: the album a photo came from, or the pool that
	// qualified it.
	Source string `json:"source"`
	// SourceKey identifies that source rather than naming it — an album id, or the pool name. The
	// filmstrip asks for neighbours by it; two albums can share a display name.
	SourceKey string `json:"source_key"`
	Pool      string `json:"pool"`
	// Burst is how many near-identical frames this moment stood in for. A frame may want to hint at
	// it; a person tuning the model definitely wants to see it.
	Burst int `json:"burst"`

	TakenAt time.Time `json:"taken_at"`
	City    string    `json:"city,omitempty"`
	Country string    `json:"country,omitempty"`

	Width    int  `json:"width"`
	Height   int  `json:"height"`
	Portrait bool `json:"portrait"`

	// ThumbHash decodes to a blurred preview in a few dozen bytes, so a client can paint something
	// plausible instantly — including on the first frame after a cold start, before any image has
	// been fetched.
	ThumbHash string `json:"thumbhash,omitempty"`

	// Faces are already normalised to fractions of the displayed image, so no client ever has to
	// know about Immich's detector-frame coordinates.
	Faces []face `json:"faces,omitempty"`

	Media mediaURLs `json:"media"`

	// Companion is a second portrait to show beside this one. Present only when the frame asked for
	// pairs and the album had one to offer — see selection/pair.go for which one.
	Companion *companion `json:"companion,omitempty"`

	// Verdict is what somebody has already said about this photograph, so the frame's menu can offer
	// to take it back rather than only to say it again.
	Verdict string `json:"verdict,omitempty"`

	// Why explains the choice. A slideshow that shows an unexpected photo is impossible to argue
	// with unless it can say how likely that source was and what it turned down first.
	Why why `json:"why"`
}

type companion struct {
	AssetID   string    `json:"asset_id"`
	TakenAt   time.Time `json:"taken_at"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	ThumbHash string    `json:"thumbhash,omitempty"`
	Faces     []face    `json:"faces,omitempty"`
	Media     mediaURLs `json:"media"`
}

type why struct {
	SourceShare float64     `json:"source_share"`
	Burst       int         `json:"burst"`
	Passed      []rejection `json:"passed,omitempty"`
	Forced      bool        `json:"forced,omitempty"`
}

type rejection struct {
	Source string `json:"source"`
	Reason string `json:"reason"`
}

type face struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
	Area float64 `json:"area"`
	// Person is who Immich thinks this is. It is what turns a rectangle into something a remote can
	// act on: without it a face box is decoration.
	Person string `json:"person,omitempty"`
	Name   string `json:"name,omitempty"`
}

type mediaURLs struct {
	Preview   string `json:"preview"`
	Thumbnail string `json:"thumbnail"`
}

type diagnostics struct {
	PoolAssets       int    `json:"pool_assets"`
	Buckets          int    `json:"buckets"`
	Moments          int    `json:"moments"`
	ExcludedRecent   int    `json:"excluded_recent"`
	ExcludedSimilar  int    `json:"excluded_similar"`
	ExcludedDisliked int    `json:"excluded_disliked"`
	Paired           int    `json:"paired"`
	PairedForFit     int    `json:"paired_for_fit"`
	DropDuplicates   int    `json:"dropped_duplicates"`
	DropScreenshots  int    `json:"dropped_screenshots"`
	DistinctSources  int    `json:"distinct_sources"`
	Seed             uint64 `json:"seed"`
	LibraryAgeMs     int64  `json:"library_age_ms"`

	Timings map[string]int64 `json:"timings_ms"`
}

func planDTO(slots []playlist.Slot, diag playlist.Diagnostics, frame config.Frame) planResponse {
	out := planResponse{
		Version:  planVersion,
		Renderer: rendererVersion(),
		Frame:    frame,
		Slots:    make([]slot, 0, len(slots)),
		Diag: diagnostics{
			PoolAssets:       diag.PoolAssets,
			Buckets:          diag.Buckets,
			Moments:          diag.Moments,
			ExcludedRecent:   diag.ExcludedRecent,
			ExcludedSimilar:  diag.ExcludedSimilar,
			ExcludedDisliked: diag.ExcludedDisliked,
			Paired:           diag.Paired,
			PairedForFit:     diag.PairedForFit,
			DropDuplicates:   diag.DroppedDuplicates,
			DropScreenshots:  diag.DroppedScreenshots,
			DistinctSources:  diag.DistinctSources,
			Seed:             diag.Seed,
			LibraryAgeMs:     diag.LibraryAge.Milliseconds(),
			Timings: map[string]int64{
				"library":    diag.LibraryTime.Milliseconds(),
				"history":    diag.HistoryTime.Milliseconds(),
				"similarity": diag.SimilarTime.Milliseconds(),
				"draw":       diag.DrawTime.Milliseconds(),
				"faces":      diag.FacesTime.Milliseconds(),
				"pairs":      diag.PairTime.Milliseconds(),
				"total":      diag.Elapsed.Milliseconds(),
			},
		},
	}

	for _, s := range slots {
		item := slot{
			AssetID:   s.Asset.ID,
			Source:    s.Source,
			SourceKey: s.SourceKey,
			Pool:      string(s.Pool),
			Burst:     s.Burst,
			TakenAt:   s.Asset.TakenAt,
			City:      s.Asset.City,
			Country:   s.Asset.Country,
			Width:     s.Asset.Width,
			Height:    s.Asset.Height,
			Portrait:  s.Asset.IsPortrait(),
			ThumbHash: encodeThumbHash(s.Asset.ThumbHash),
			Verdict:   s.Verdict,
			Media: mediaURLs{
				Preview:   "/media/" + s.Asset.ID + "?size=preview",
				Thumbnail: "/media/" + s.Asset.ID + "?size=thumbnail",
			},
		}
		if s.Companion != nil {
			c := &companion{
				AssetID:   s.Companion.ID,
				TakenAt:   s.Companion.TakenAt,
				Width:     s.Companion.Width,
				Height:    s.Companion.Height,
				ThumbHash: encodeThumbHash(s.Companion.ThumbHash),
				Media: mediaURLs{
					Preview:   "/media/" + s.Companion.ID + "?size=preview",
					Thumbnail: "/media/" + s.Companion.ID + "?size=thumbnail",
				},
			}
			for _, f := range s.CompanionFaces {
				c.Faces = append(c.Faces, faceDTO(f))
			}
			item.Companion = c
		}
		item.Why = why{SourceShare: s.Share, Burst: s.Burst, Forced: s.Forced}
		for _, p := range s.Passed {
			item.Why.Passed = append(item.Why.Passed, rejection{Source: p.Bucket, Reason: p.Reason})
		}
		for _, f := range s.Faces {
			item.Faces = append(item.Faces, faceDTO(f))
		}
		out.Slots = append(out.Slots, item)
	}
	return out
}

func faceDTO(f immich.Face) face {
	x, y, w, h := f.Rect()
	return face{X: x, Y: y, W: w, H: h, Area: f.Area(), Person: f.PersonID, Name: f.PersonName}
}

func manualWeight(manual map[string]float64, key string) float64 {
	if w, ok := manual[key]; ok {
		return w
	}
	return 1
}

type bucket struct {
	Key     string  `json:"key"`
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	Assets  int     `json:"assets"`
	Moments int     `json:"moments"`
	Counted float64 `json:"counted_moments"`
	Exempt  bool    `json:"exempt"`
	Spread  int     `json:"spread_days"`
	Weight  float64 `json:"weight"`
	Share   float64 `json:"share"`
	Manual  float64 `json:"manual"`
	Event   bool    `json:"event"`
}

func bucketsDTO(buckets []selection.Bucket, eventSpreadDays int, manual map[string]float64) []bucket {
	total := 0.0
	for _, b := range buckets {
		total += b.Weight
	}

	out := make([]bucket, 0, len(buckets))
	for _, b := range buckets {
		share := 0.0
		if total > 0 {
			share = b.Weight / total
		}
		out = append(out, bucket{
			Key:     b.Key,
			Name:    b.Name,
			Kind:    string(b.Kind),
			Assets:  b.Assets(),
			Moments: len(b.Clusters),
			Counted: b.EffectiveMoments,
			Exempt:  b.Exempt,
			Spread:  b.SpreadDays,
			Weight:  b.Weight,
			Share:   share,
			Manual:  manualWeight(manual, b.Key),
			// Reported rather than recomputed in the browser: the threshold that decides this is a
			// setting, and two places deciding it separately is how they drift apart.
			Event: eventSpreadDays > 0 && b.SpreadDays <= eventSpreadDays,
		})
	}
	return out
}
