// Package immichtest is an in-memory photo library, for testing everything above the transport.
//
// The selection model and the planner are the parts most worth testing and the parts hardest to
// reach: both sit behind immich.Source, whose real implementations want a Postgres instance with
// Immich's schema in it. That is a fixture nobody will keep working, so the interesting logic went
// untested — which is how a planner that quietly wrote forty history rows per hand-over shipped.
//
// So: one fake, shared. It is deliberately not clever. It stores what it is given and answers
// questions about it, and the only behaviour it simulates is the two things that make callers
// wrong — errors, and an embedding index that has opinions.
package immichtest

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"chromatrope/brain/internal/immich"
)

// Library implements immich.Source over slices.
type Library struct {
	Users_  []immich.User
	Albums_ []immich.Album
	Assets  []immich.Asset
	FaceMap map[string][]immich.Face
	People_ []immich.Person

	// Neighbours answers SimilarTo: asset id to the ids that look like it. Distance is compared
	// against MaxDistance, so a test can express "these two are near-duplicates" and nothing else.
	Neighbours map[string][]Near

	// Fail makes a named method return an error, so callers can be tested for what they do when the
	// library is unreachable rather than only for the happy path.
	Fail map[string]error

	// Calls counts each method, which is how "does the planner ask the embeddings once per slot or
	// once per plan" becomes a question with an answer.
	Calls map[string]int

	// Passwords is what Authenticate accepts, by email. An account absent from here has no
	// password, which is how an OAuth-only account behaves on a real server.
	Passwords map[string]string

	closed bool
}

// Near is one neighbour and how far away the embeddings put it.
type Near struct {
	ID       string
	Distance float64
}

// New returns an empty library.
func New() *Library {
	return &Library{
		FaceMap:    map[string][]immich.Face{},
		Neighbours: map[string][]Near{},
		Fail:       map[string]error{},
		Calls:      map[string]int{},
		Passwords:  map[string]string{},
	}
}

// Album adds an album and n assets in it, one per interval starting at start. The spread it reports
// follows from the times, so an event and a collection differ in this fake the way they do in a real
// library rather than by being labelled.
func (l *Library) Album(id, name string, n int, start time.Time, interval time.Duration) *Library {
	first, last := start, start
	for i := range n {
		at := start.Add(time.Duration(i) * interval)
		if at.After(last) {
			last = at
		}
		l.Assets = append(l.Assets, immich.Asset{
			ID:                fmt.Sprintf("%s-%d", id, i),
			Type:              immich.TypeImage,
			TakenAt:           at,
			AddedAt:           at,
			Width:             4000,
			Height:            3000,
			FileSize:          5 << 20,
			HasCameraMetadata: true,
			AlbumIDs:          []string{id},
			Pools:             []immich.Pool{immich.PoolAlbum},
		})
	}
	l.Albums_ = append(l.Albums_, immich.Album{
		ID: id, Name: name, Assets: n,
		SpreadDays: int(last.Sub(first).Hours() / 24),
		LatestAt:   last,
	})
	return l
}

// Portraits reshapes the given assets so they are taller than wide, which is what pairing is about.
func (l *Library) Portraits(ids ...string) *Library {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	for i := range l.Assets {
		if want[l.Assets[i].ID] {
			l.Assets[i].Width, l.Assets[i].Height = 3000, 4000
		}
	}
	return l
}

// Shape sets one asset's dimensions, for the cases where the exact pixel count is the point.
func (l *Library) Shape(id string, w, h int) *Library {
	for i := range l.Assets {
		if l.Assets[i].ID == id {
			l.Assets[i].Width, l.Assets[i].Height = w, h
		}
	}
	return l
}

// Face puts a person in a photograph.
func (l *Library) Face(assetID, personID, name string) *Library {
	l.FaceMap[assetID] = append(l.FaceMap[assetID], immich.Face{
		AssetID: assetID, X1: 100, Y1: 100, X2: 300, Y2: 400,
		FrameW: 1000, FrameH: 1000, PersonID: personID, PersonName: name,
	})
	for i := range l.People_ {
		if l.People_[i].ID == personID {
			l.People_[i].Assets++
			return l
		}
	}
	l.People_ = append(l.People_, immich.Person{ID: personID, Name: name, Assets: 1})
	return l
}

// Alike declares that two assets look the same to the embeddings.
func (l *Library) Alike(a, b string, distance float64) *Library {
	l.Neighbours[a] = append(l.Neighbours[a], Near{ID: b, Distance: distance})
	l.Neighbours[b] = append(l.Neighbours[b], Near{ID: a, Distance: distance})
	return l
}

// IDs lists every asset, in the order they were added.
func (l *Library) IDs() []string {
	out := make([]string, 0, len(l.Assets))
	for _, a := range l.Assets {
		out = append(out, a.ID)
	}
	return out
}

func (l *Library) note(method string) error {
	if l.Calls == nil {
		l.Calls = map[string]int{}
	}
	l.Calls[method]++
	return l.Fail[method]
}

func (l *Library) Users(ctx context.Context) ([]immich.User, error) {
	if err := l.note("Users"); err != nil {
		return nil, err
	}
	return l.Users_, nil
}

// Authenticate matches against Passwords, which a test fills in for the accounts it cares about.
// An account with no entry has no password, which is exactly how an OAuth-only account behaves.
func (l *Library) Authenticate(ctx context.Context, email, password string) (immich.User, error) {
	if err := l.note("Authenticate"); err != nil {
		return immich.User{}, err
	}
	for _, u := range l.Users_ {
		if !strings.EqualFold(u.Email, email) {
			continue
		}
		if want, ok := l.Passwords[u.Email]; !ok || want != password {
			return immich.User{}, immich.ErrBadCredentials
		}
		if !u.Admin {
			return immich.User{}, immich.ErrNotAdmin
		}
		return u, nil
	}
	return immich.User{}, immich.ErrBadCredentials
}

func (l *Library) ResolveViewers(ctx context.Context, refs []string) ([]immich.User, error) {
	if err := l.note("ResolveViewers"); err != nil {
		return nil, err
	}
	var out []immich.User
	for _, ref := range refs {
		found := false
		for _, u := range l.Users_ {
			if u.ID == ref || u.Email == ref || u.Name == ref {
				out, found = append(out, u), true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("no such user: %s", ref)
		}
	}
	return out, nil
}

func (l *Library) Albums(ctx context.Context, viewers []string) ([]immich.Album, error) {
	if err := l.note("Albums"); err != nil {
		return nil, err
	}
	return l.Albums_, nil
}

func (l *Library) Pool(ctx context.Context, spec immich.PoolSpec) ([]immich.Asset, error) {
	if err := l.note("Pool"); err != nil {
		return nil, err
	}
	keep := map[string]bool{}
	for _, id := range spec.AlbumIDs {
		keep[id] = true
	}
	var out []immich.Asset
	for _, a := range l.Assets {
		if a.Type == immich.TypeVideo && !spec.IncludeVideos {
			continue
		}
		if len(keep) > 0 {
			in := false
			for _, id := range a.AlbumIDs {
				in = in || keep[id]
			}
			if !in {
				continue
			}
		}
		out = append(out, a)
	}
	return out, nil
}

func (l *Library) Faces(ctx context.Context, assetIDs []string) (map[string][]immich.Face, error) {
	if err := l.note("Faces"); err != nil {
		return nil, err
	}
	if len(assetIDs) == 0 {
		return l.FaceMap, nil
	}
	out := map[string][]immich.Face{}
	for _, id := range assetIDs {
		if f, ok := l.FaceMap[id]; ok {
			out[id] = f
		}
	}
	return out, nil
}

func (l *Library) People(ctx context.Context, assetIDs []string) ([]immich.Person, error) {
	if err := l.note("People"); err != nil {
		return nil, err
	}
	if len(assetIDs) == 0 {
		return l.People_, nil
	}
	// Counted over the given assets, the way the real one does: a person's count is how much of
	// *this* pool they are in, not how much of the library.
	within := map[string]bool{}
	for _, id := range assetIDs {
		within[id] = true
	}
	counts := map[string]int{}
	for assetID, faces := range l.FaceMap {
		if !within[assetID] {
			continue
		}
		seen := map[string]bool{}
		for _, f := range faces {
			if f.PersonID != "" && !seen[f.PersonID] {
				counts[f.PersonID]++
				seen[f.PersonID] = true
			}
		}
	}
	var out []immich.Person
	for _, p := range l.People_ {
		if n := counts[p.ID]; n > 0 {
			p.Assets = n
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Assets > out[j].Assets })
	return out, nil
}

func (l *Library) PersonThumbnail(ctx context.Context, personID string) (string, error) {
	if err := l.note("PersonThumbnail"); err != nil {
		return "", err
	}
	for _, p := range l.People_ {
		if p.ID == personID {
			return "/thumbs/" + p.ID + ".jpg", nil
		}
	}
	return "", immich.ErrNoRendition
}

func (l *Library) RenditionInfo(ctx context.Context, assetID string, kind immich.Rendition) (immich.RenditionInfo, error) {
	if err := l.note("RenditionInfo"); err != nil {
		return immich.RenditionInfo{}, err
	}
	for _, a := range l.Assets {
		if a.ID == assetID {
			return immich.RenditionInfo{
				Path:        fmt.Sprintf("/media/%s/%s.jpg", kind, a.ID),
				Width:       a.Width,
				Height:      a.Height,
				Orientation: a.Orientation,
			}, nil
		}
	}
	return immich.RenditionInfo{}, immich.ErrNoRendition
}

func (l *Library) SimilarTo(ctx context.Context, refIDs []string, perRef int, maxDistance float64) (map[string]bool, error) {
	if err := l.note("SimilarTo"); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, ref := range refIDs {
		n := 0
		for _, near := range l.Neighbours[ref] {
			if near.Distance > maxDistance || n >= perRef {
				continue
			}
			out[near.ID] = true
			n++
		}
	}
	return out, nil
}

func (l *Library) Close() { l.closed = true }

// Closed reports whether whoever owned this library let go of it.
func (l *Library) Closed() bool { return l.closed }
