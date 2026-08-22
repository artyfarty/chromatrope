package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"chromatrope/brain/internal/config"
	"chromatrope/brain/internal/hass"
	"chromatrope/brain/internal/store"
)

// HASSSettings is the instance the entity widgets read from.
//
// This is a credential, and by the project's own rule credentials come from the config file. It is
// here as well because of who does the work: the person deciding which thermostat appears in which
// corner is the person who has to point the brain at Home Assistant, and sending them to a shell on
// the NAS to paste a token in beside the widgets it powers is a worse answer than keeping the two
// together. The file still works and is still what a fresh install reads; this overrides it once
// somebody has typed one in.
type HASSSettings struct {
	BaseURL     string `json:"base_url"`
	Token       string `json:"token"`
	InsecureTLS bool   `json:"insecure_tls"`
}

// Configured reports whether there is an instance to talk to.
func (h HASSSettings) Configured() bool { return h.BaseURL != "" && h.Token != "" }

// Client renders the connector's own configuration.
func (h HASSSettings) Client() hass.Config {
	return hass.Config{BaseURL: h.BaseURL, Token: h.Token, InsecureTLS: h.InsecureTLS}
}

// LoadHASSSettings returns the stored instance, falling back to the config file. Anything stored
// wins: the file is the day-one setup, and what somebody typed into the console is a later decision
// about the same thing.
func LoadHASSSettings(ctx context.Context, hist *store.Store, cfg config.HASS) (HASSSettings, error) {
	from := HASSSettings{BaseURL: cfg.BaseURL, Token: cfg.Token, InsecureTLS: cfg.InsecureTLS}

	raw, err := hist.LoadSettings(ctx, store.KeyHASS)
	if err != nil || raw == nil {
		return from, err
	}
	var saved HASSSettings
	if err := json.Unmarshal(raw, &saved); err != nil {
		// Unreadable stored credentials must not stop the brain: fall back to the file, which is
		// the whole reason the file still exists.
		return from, nil
	}
	return saved, nil
}

// LoadImmichLink returns the browser-facing Immich address the console last stored.
func LoadImmichLink(ctx context.Context, hist *store.Store) (string, error) {
	raw, err := hist.LoadSettings(ctx, store.KeyImmichURL)
	if err != nil || raw == nil {
		return "", err
	}
	return string(raw), nil
}

// widgets is the current value of every entity the overlay shows. A screen reads this once on
// startup and is pushed changes afterwards; polling it would defeat the point of the event stream.
func (s *Server) widgets(w http.ResponseWriter, r *http.Request) {
	if s.hass == nil {
		ok(w, hass.Snapshot{Tiles: map[string]hass.Tile{}})
		return
	}
	ok(w, s.hass.Snapshot())
}

// widgetCommand is a remote control acting on what is on screen.
//
// The watcher only accepts entities that some widget currently shows, which is the whole of the
// authorisation model here: the brain's HTTP surface is unauthenticated because it serves a
// television on a home network, so the set of things it can be made to do has to be bounded by
// something. "What somebody deliberately put on a frame" is a bound a person can see.
func (s *Server) widgetCommand(w http.ResponseWriter, r *http.Request) {
	if s.hass == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("home assistant is not configured"))
		return
	}
	var cmd hass.Command
	if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.hass.Apply(r.Context(), cmd); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	ok(w, map[string]any{"accepted": true})
}

// getHASS describes the connection without ever handing the token back. A console that can display
// a stored credential is a console that will eventually display it to a screenshot.
func (s *Server) getHASS(w http.ResponseWriter, r *http.Request) {
	s.hassMu.Lock()
	set := s.hassSet
	s.hassMu.Unlock()

	body := map[string]any{
		"base_url":     set.BaseURL,
		"insecure_tls": set.InsecureTLS,
		"token_set":    set.Token != "",
		"configured":   set.Configured(),
	}
	if s.hass != nil {
		snap := s.hass.Snapshot()
		body["error"] = snap.Error
		body["watching"] = len(snap.Tiles)
		body["updated_at"] = nullableTime(snap.UpdatedAt)
	}
	ok(w, body)
}

// putHASS points the brain at an instance.
func (s *Server) putHASS(w http.ResponseWriter, r *http.Request) {
	if s.hass == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("the entity connector is not running"))
		return
	}

	var body struct {
		BaseURL string `json:"base_url"`
		// A pointer, so that "leave the token alone" and "clear the token" are different requests.
		// The console never receives the stored token, so it cannot send it back unchanged.
		Token       *string `json:"token"`
		InsecureTLS bool    `json:"insecure_tls"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}

	s.hassMu.Lock()
	set := s.hassSet
	set.BaseURL = trimURL(body.BaseURL)
	set.InsecureTLS = body.InsecureTLS
	if body.Token != nil {
		set.Token = *body.Token
	}
	s.hassSet = set
	s.hassMu.Unlock()

	raw, err := json.Marshal(set)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.hist.SaveSettings(r.Context(), store.KeyHASS, raw); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.hass.Configure(set.Client())

	// Report whether it actually works, rather than only whether it saved. A token pasted with a
	// missing character otherwise looks exactly like a token that works, until somebody notices a
	// blank tile a day later.
	//
	// The check does not gate the save: an instance that happens to be rebooting is not a reason to
	// refuse to write down its address.
	reach := "ok"
	if set.Configured() {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		if states, err := s.hass.All(ctx); err != nil {
			reach = err.Error()
		} else {
			reach = "reached, " + strconv.Itoa(len(states)) + " entities"
		}
	} else {
		reach = "not configured"
	}

	s.PublishWidgets()
	ok(w, map[string]any{
		"base_url":     set.BaseURL,
		"insecure_tls": set.InsecureTLS,
		"token_set":    set.Token != "",
		"configured":   set.Configured(),
		"check":        reach,
	})
}

// hassEntities feeds the console's entity picker. Typing an entity id from memory is how a widget
// ends up quietly showing nothing, and Home Assistant already knows the list.
func (s *Server) hassEntities(w http.ResponseWriter, r *http.Request) {
	if s.hass == nil || !s.hass.Configured() {
		ok(w, []any{})
		return
	}
	states, err := s.hass.All(r.Context())
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}

	wanted := r.URL.Query().Get("domain")
	out := make([]map[string]any, 0, len(states))
	for _, st := range states {
		domain := hass.Domain(st.EntityID)
		if wanted != "" && domain != wanted {
			continue
		}
		tile := hass.Read(st)
		out = append(out, map[string]any{
			"entity": st.EntityID,
			"domain": domain,
			"name":   tile.Name,
			"state":  st.State,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i]["name"].(string) < out[j]["name"].(string)
	})
	ok(w, out)
}

// trimURL forgives the trailing slash and the surrounding whitespace a pasted address arrives with.
func trimURL(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), "/")
}
