package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"chromatrope/brain/internal/store"
)

// What a viewer can say about a photograph from the sofa, and what the brain does about it.
//
// Deliberately kept here rather than written back to Immich as a rating or an album: Immich's
// database is read-only to us, always. A judgement made from a photo frame is also a different thing
// from a judgement made while editing — "not on the wall, thank you" is not "delete this".

func (s *Server) setVerdict(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AssetID string `json:"asset_id"`
		Verdict string `json:"verdict"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if body.AssetID == "" {
		fail(w, http.StatusBadRequest, errors.New("asset_id is required"))
		return
	}
	switch body.Verdict {
	case store.VerdictLike, store.VerdictDislike, store.VerdictNone:
	default:
		fail(w, http.StatusBadRequest, errors.New("verdict must be like, dislike or none"))
		return
	}
	// Which screen said it, from its token: "who threw this out" is worth being able to answer,
	// and it is not worth taking the asker's word for.
	if err := s.hist.SetVerdict(r.Context(), body.AssetID, body.Verdict, deviceName(r), time.Now()); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}

	// A photograph thrown out has to leave the batch every screen is holding, not merely the next
	// one drawn — otherwise it comes round again on the other television in twenty minutes and the
	// verdict looks like it did nothing.
	if body.Verdict == store.VerdictDislike {
		s.events_.publish("selection")
	}
	ok(w, map[string]any{"asset_id": body.AssetID, "verdict": body.Verdict})
}

// verdicts lists what has been said, with enough of each photograph to recognise it. Where a card
// links to — Immich, where something can actually be done about it — is composed by the console
// from the one address in `GET /api/immich`, rather than repeated per item here: the same link built
// in two places is how it came to be built in neither.
func (s *Server) verdicts(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("verdict")
	switch kind {
	case "", store.VerdictLike, store.VerdictDislike:
	default:
		fail(w, http.StatusBadRequest, errors.New("verdict must be like or dislike"))
		return
	}

	recorded, err := s.hist.Verdicts(r.Context(), kind)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}

	// The library snapshot is what turns an id back into a photograph. An asset that has since left
	// the pool — the album was deselected, or it was deleted in Immich — still lists, because a
	// verdict on something no longer visible is exactly what somebody would want to find and clear.
	_, assets, _, err := s.planner.Library(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	byID := make(map[string]int, len(assets))
	for i := range assets {
		byID[assets[i].ID] = i
	}

	out := make([]map[string]any, 0, len(recorded))
	for _, v := range recorded {
		item := map[string]any{
			"asset_id":  v.AssetID,
			"verdict":   v.Verdict,
			"device":    v.Device,
			"at":        v.At,
			"thumbnail": "/media/" + v.AssetID + "?size=thumbnail",
			"in_pool":   false,
		}
		if i, found := byID[v.AssetID]; found {
			a := assets[i]
			item["in_pool"] = true
			item["taken_at"] = a.TakenAt
			item["width"], item["height"] = a.Width, a.Height
			item["city"], item["country"] = a.City, a.Country
		}
		out = append(out, item)
	}
	ok(w, out)
}

// immichLink is where a person's browser can reach Immich, which is not necessarily where the brain
// reaches it: a sidecar talks to the database and the disk and may never have been told a URL at
// all. Stored alongside the other things the console configures.
func (s *Server) immichLink() string {
	s.hassMu.Lock()
	stored := s.immichURL
	s.hassMu.Unlock()
	if stored != "" {
		return stored
	}
	return strings.TrimRight(s.cfg.Immich.API.BaseURL, "/")
}

func (s *Server) getImmichLink(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{"public_url": s.immichLink()})
}

func (s *Server) putImmichLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PublicURL string `json:"public_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	url := trimURL(body.PublicURL)

	if err := s.hist.SaveSettings(r.Context(), store.KeyImmichURL, []byte(url)); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.hassMu.Lock()
	s.immichURL = url
	s.hassMu.Unlock()

	ok(w, map[string]any{"public_url": s.immichLink()})
}

// strip is the filmstrip's data: what else was there, in the source this photograph came from.
func (s *Server) strip(w http.ResponseWriter, r *http.Request) {
	source := r.URL.Query().Get("source")
	assetID := r.URL.Query().Get("asset_id")
	if source == "" || assetID == "" {
		fail(w, http.StatusBadRequest, errors.New("source and asset_id are required"))
		return
	}

	strip, err := s.planner.Neighbours(r.Context(), source, assetID, intParam(r, "n", 40))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}

	// A photograph stepped onto from the strip becomes the slot the slideshow is showing, so each
	// frame carries what a slot carries: the caption reads its place and date, the pan aims at its
	// faces, and the action menu knows what has already been said about it.
	verdicts, err := s.hist.Verdicts(r.Context(), "")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	said := make(map[string]string, len(verdicts))
	for _, v := range verdicts {
		said[v.AssetID] = v.Verdict
	}

	frames := make([]map[string]any, 0, len(strip.Assets))
	for _, a := range strip.Assets {
		item := map[string]any{
			"asset_id":   a.ID,
			"source":     strip.Name,
			"source_key": strip.Source,
			"taken_at":   a.TakenAt,
			"city":       a.City,
			"country":    a.Country,
			"width":      a.Width,
			"height":     a.Height,
			"portrait":   a.IsPortrait(),
			"thumbhash":  encodeThumbHash(a.ThumbHash),
			"verdict":    said[a.ID],
			"media": map[string]any{
				"preview":   "/media/" + a.ID + "?size=preview",
				"thumbnail": "/media/" + a.ID + "?size=thumbnail",
			},
		}
		boxes := []face{}
		for _, f := range strip.Faces[a.ID] {
			boxes = append(boxes, faceDTO(f))
		}
		item["faces"] = boxes
		frames = append(frames, item)
	}
	ok(w, map[string]any{
		"source": strip.Source, "name": strip.Name, "at": strip.At, "frames": frames,
	})
}
