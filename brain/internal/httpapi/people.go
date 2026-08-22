package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"chromatrope/brain/internal/immich"
	"chromatrope/brain/internal/selection"
)

// Who is in the library, and how much of the wall each of them gets.
//
// The same shape as the album weights on purpose: a multiplier per person where 0 means never, so a
// ban is the bottom of a scale rather than a separate list with its own rules.

func (s *Server) people(w http.ResponseWriter, r *http.Request) {
	_, assets, _, err := s.planner.Library(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	ids := make([]string, 0, len(assets))
	for _, a := range assets {
		ids = append(ids, a.ID)
	}

	// Counted over the pool by default, because the number that matters for balancing is how often
	// somebody would come up on the wall. But somebody looking for a face to ban may well be looking
	// for one that is *not* in the pool today — the album it lives in is deselected, and the person
	// is invisible precisely when they most need finding. So the whole library is a query away.
	everyone := r.URL.Query().Get("scope") == "library"

	inPool := map[string]int{}
	pooled, err := s.src.People(r.Context(), ids)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	for _, p := range pooled {
		inPool[p.ID] = p.Assets
	}

	people := pooled
	if everyone {
		if people, err = s.src.People(r.Context(), nil); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}

	// Photographs of no one are a participant in the balancing like anybody else — usually the
	// largest one — so they are listed like anybody else, with a count and a multiplier of their
	// own. Leaving them out of the list would leave the biggest lever invisible.
	withFaces := map[string]bool{}
	faces, err := s.src.Faces(r.Context(), ids)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	for id, fs := range faces {
		for _, f := range fs {
			if f.PersonID != "" {
				withFaces[id] = true
				break
			}
		}
	}
	faceless := len(assets) - len(withFaces)
	// "No one" is a statement about the pool: it is how many of the photographs on offer have nobody
	// in them. Across the whole library it would be a number about photographs that are not on offer,
	// which is not the same thing and would not mean anything.
	if faceless > 0 && !everyone {
		people = append([]immich.Person{{
			ID: selection.NoOne, Name: "no one", Assets: faceless,
		}}, people...)
	}

	sel := s.planner.Settings()
	total := 0
	for _, p := range people {
		total += p.Assets
	}

	out := make([]map[string]any, 0, len(people))
	for _, p := range people {
		name := p.Name
		if name == "" {
			// Immich clusters faces long before anybody names them, and an unnamed cluster is still
			// somebody who can be on the wall too often.
			name = "unnamed"
		}
		share := 0.0
		if total > 0 {
			share = float64(p.Assets) / float64(total)
		}
		item := map[string]any{
			"id":     p.ID,
			"name":   name,
			"named":  p.Name != "",
			"assets": p.Assets,
			"share":  share,
			"hidden": p.Hidden,
			"weight": faceWeight(sel.FaceWeights, p.ID),
			"face":   "/media/person/" + p.ID,
		}
		item["in_pool"] = inPool[p.ID] > 0
		item["pool_assets"] = inPool[p.ID]
		if p.ID == selection.NoOne {
			item["in_pool"] = true
			item["name"] = "no one"
			item["named"] = true
			item["face"] = ""
		}
		out = append(out, item)
	}
	ok(w, out)
}

// setFaceWeight is the remote's end of the same list the console edits: from the sofa the only
// useful setting is zero, but it writes to the same map so there is one place the answer lives.
func (s *Server) setFaceWeight(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Person string   `json:"person"`
		Weight *float64 `json:"weight"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if body.Person == "" {
		fail(w, http.StatusBadRequest, errors.New("person is required"))
		return
	}

	sel := s.planner.Settings()
	if sel.FaceWeights == nil {
		sel.FaceWeights = map[string]float64{}
	}
	if body.Weight == nil || *body.Weight == 1 {
		delete(sel.FaceWeights, body.Person)
	} else {
		sel.FaceWeights[body.Person] = *body.Weight
	}

	if err := s.planner.UpdateSettings(r.Context(), sel); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	// Who is eligible has changed, so the batch every screen is holding was chosen under rules that
	// no longer apply.
	s.events_.publish("selection")
	ok(w, map[string]any{"person": body.Person, "weight": faceWeight(s.planner.Settings().FaceWeights, body.Person)})
}

func faceWeight(weights map[string]float64, id string) float64 {
	if w, set := weights[id]; set {
		return w
	}
	return 1
}

// servePersonFace serves the crop Immich made of somebody's face. A list of names is a list of
// names; a list of faces is something a person can actually recognise themselves in.
func (s *Server) servePersonFace(w http.ResponseWriter, r *http.Request) {
	path, err := s.src.PersonThumbnail(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, "no face crop", http.StatusNotFound)
		return
	}
	s.media.ServeStored(w, r, path)
}
