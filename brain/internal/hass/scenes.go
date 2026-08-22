package hass

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"
)

// Scene is one scene a light takes part in, as the frame offers it.
type Scene struct {
	Entity string `json:"entity"`
	Name   string `json:"name"`
	// Colour is what this light becomes in that scene, when it can be worked out. It is the label:
	// scene names like "HueRed" add nothing next to a red swatch, and the ones that do not describe
	// a colour at all are exactly the ones a name would not help with either.
	Colour string `json:"colour,omitempty"`
	// Brightness is what this light is set to, as a percentage. Two scenes routinely give a light
	// the same colour at different levels, and then brightness is the only thing that can tell a
	// frame which of them it is currently looking at.
	Brightness *int `json:"brightness,omitempty"`
	// TurnsOn distinguishes "this scene makes the light red" from "this scene turns everything off",
	// which is otherwise a guess from the name.
	TurnsOn bool `json:"turns_on"`
	// ActivatedAt is when this scene was last turned on, which is the one fact that settles which
	// scene a light is currently showing. Two scenes can leave a lamp looking identical — colour and
	// brightness then cannot tell them apart at all — but only one of them was the last to be run.
	//
	// Home Assistant gives this away for free: a scene entity's *state* is the timestamp of its last
	// activation. It costs one small request per scene per poll to keep fresh, which is why the
	// scene entities are watched alongside the widgets rather than only indexed every five minutes.
	ActivatedAt *time.Time `json:"activated_at,omitempty"`
}

// Finding a light's scenes takes two different sources, because neither alone is enough.
//
//  1. **Which scenes include the light** is in state and is free: every `scene.*` entity carries an
//     `entity_id` attribute listing what it controls.
//  2. **What colour the light takes in each** exists only in the scene *config*, one REST call per
//     scene at `/api/config/scene/config/<numeric id>`, and only for scenes Home Assistant manages
//     itself. A scene defined in YAML without an `id`, or one belonging to an integration, has no
//     config endpoint; it activates fine and simply has no swatch.
//
// Both are cached hard. Scene membership changes when somebody edits a scene, which is not
// something a photo frame needs to notice within five seconds.
const sceneIndexTTL = 5 * time.Minute

type sceneConfig struct {
	ID       string                       `json:"id"`
	Name     string                       `json:"name"`
	Entities map[string]sceneConfigEntity `json:"entities"`
}

// A scene's per-entity target is either a plain state string or an object. Home Assistant emits
// both, so accept both rather than dropping half the scenes on a type error.
type sceneConfigEntity struct {
	State      string    `json:"state"`
	RGBColor   []float64 `json:"rgb_color"`
	Kelvin     *float64  `json:"color_temp_kelvin"`
	Brightness *float64  `json:"brightness"`
}

// refreshScenes rebuilds the light → scenes index. Called only when some widget asks for scenes.
func (w *Watcher) refreshScenes(ctx context.Context) {
	w.mu.RLock()
	lights := append([]string(nil), w.wantScenes...)
	stale := time.Since(w.sceneAt) > sceneIndexTTL
	client := w.client
	w.mu.RUnlock()

	if len(lights) == 0 || !stale || !client.Configured() {
		return
	}

	states, err := client.States(ctx)
	if err != nil {
		return // the tiles keep the scenes they had; a missing swatch is not worth a blank tile
	}

	wanted := map[string]bool{}
	for _, l := range lights {
		wanted[l] = true
	}

	// Which scenes mention which light, and the numeric id needed to ask for their colours.
	index := map[string][]Scene{}
	ids := map[string]string{} // scene entity -> numeric id
	for _, st := range states {
		if !strings.HasPrefix(st.EntityID, "scene.") {
			continue
		}
		members := attrStrings(st.Attributes, "entity_id")
		if len(members) == 0 {
			continue
		}
		if id := attrString(st.Attributes, "id", ""); id != "" {
			ids[st.EntityID] = id
		}
		name := attrString(st.Attributes, "friendly_name", prettyName(st.EntityID))
		for _, m := range members {
			if wanted[m] {
				index[m] = append(index[m], Scene{Entity: st.EntityID, Name: name, TurnsOn: true})
			}
		}
	}

	// Colours, for the scenes that have a config to ask for.
	for light, scenes := range index {
		for i := range scenes {
			id := ids[scenes[i].Entity]
			if id == "" {
				continue
			}
			cfg, ok := w.sceneConfig(ctx, client, id)
			if !ok {
				continue
			}
			target, ok := cfg.Entities[light]
			if !ok {
				continue
			}
			scenes[i].TurnsOn = target.State != "off"
			scenes[i].Colour = sceneColour(target)
			if target.Brightness != nil {
				pct := int(math.Round(*target.Brightness / 255 * 100))
				scenes[i].Brightness = &pct
			}
		}
		sort.Slice(scenes, func(i, j int) bool { return scenes[i].Name < scenes[j].Name })
	}

	w.mu.Lock()
	w.scenes = index
	w.sceneAt = time.Now()
	w.mu.Unlock()
}

func (w *Watcher) sceneConfig(ctx context.Context, client *Client, id string) (sceneConfig, bool) {
	w.mu.RLock()
	cfg, cached := w.sceneCfg[id]
	w.mu.RUnlock()
	if cached {
		return cfg, cfg.ID != "" || len(cfg.Entities) > 0
	}

	var fetched sceneConfig
	err := client.do(ctx, "GET", "/api/config/scene/config/"+id, nil, &fetched)

	w.mu.Lock()
	if w.sceneCfg == nil {
		w.sceneCfg = map[string]sceneConfig{}
	}
	// Cache the failure too: a YAML scene with no config endpoint 404s every time, and asking it
	// again every five minutes for the life of the process is a round trip to learn nothing.
	w.sceneCfg[id] = fetched
	w.mu.Unlock()

	return fetched, err == nil
}

func sceneColour(target sceneConfigEntity) string {
	if len(target.RGBColor) >= 3 {
		return hex(clampByte(target.RGBColor[0]), clampByte(target.RGBColor[1]),
			clampByte(target.RGBColor[2]))
	}
	if target.Kelvin != nil {
		return hex(kelvinToRGB(*target.Kelvin))
	}
	return ""
}

// sceneList returns the cached scenes for a light, stamped with when each was last activated.
func (w *Watcher) sceneList(light string) []Scene {
	w.mu.RLock()
	defer w.mu.RUnlock()

	scenes := w.scenes[light]
	if len(scenes) == 0 {
		return nil
	}
	out := make([]Scene, len(scenes))
	copy(out, scenes)
	for i := range out {
		if at, known := w.sceneRun[out[i].Entity]; known {
			run := at
			out[i].ActivatedAt = &run
		}
	}
	return out
}

// sceneEntities is every scene entity worth watching: the ones belonging to lights whose widgets
// offer scenes. Polled with the widgets, because "which scene is on" changes when somebody presses
// something and is stale the moment it is.
func (w *Watcher) sceneEntities() []string {
	w.mu.RLock()
	defer w.mu.RUnlock()

	seen := map[string]bool{}
	out := []string{}
	for _, light := range w.wantScenes {
		for _, s := range w.scenes[light] {
			if !seen[s.Entity] {
				seen[s.Entity] = true
				out = append(out, s.Entity)
			}
		}
	}
	return out
}

// noteSceneRuns records when each scene was last activated, from its own state.
func (w *Watcher) noteSceneRuns(runs map[string]time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.sceneRun == nil {
		w.sceneRun = map[string]time.Time{}
	}
	for entity, at := range runs {
		w.sceneRun[entity] = at
	}
}
