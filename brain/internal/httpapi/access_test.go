package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

// Every route is one of three things, and the difference between them is the whole model. This is
// the test that would have to be edited to make a mistake here, which is the point of writing it
// as a list rather than as prose.
func TestNothingIsOpenThatShouldNotBe(t *testing.T) {
	h, _, _ := brain(t)

	for _, c := range []struct {
		method, path string
		body         any
		// screenMay is whether a paired television — as opposed to an administrator — may do this.
		screenMay bool
	}{
		{"GET", "/api/status", nil, false},
		{"GET", "/api/settings", nil, false},
		{"PUT", "/api/settings", map[string]any{}, false},
		{"GET", "/api/albums", nil, false},
		{"GET", "/api/buckets", nil, false},
		{"GET", "/api/plan?n=1", nil, false},
		{"GET", "/api/verdicts", nil, false},
		{"GET", "/api/hass", nil, false},
		{"GET", "/api/devices", nil, false},
		{"PUT", "/api/frame", map[string]any{}, false},
		{"POST", "/api/refresh", nil, false},
		{"POST", "/api/history/prune", nil, false},

		{"GET", "/api/frame", nil, true},
		{"GET", "/api/strip?source=trip&asset_id=trip-1", nil, true},
		{"GET", "/api/people", nil, true},
		{"GET", "/api/widgets", nil, true},
		{"GET", "/media/trip-1", nil, true},
	} {
		name := c.method + " " + c.path

		if rec := do(t, h.anon(), c.method, c.path, c.body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s answered a stranger with %d, not 401", name, rec.Code)
		}

		screen := do(t, h.screen("tv"), c.method, c.path, c.body)
		if c.screenMay && screen.Code == http.StatusUnauthorized {
			t.Errorf("%s refused a paired screen", name)
		}
		if !c.screenMay && screen.Code != http.StatusUnauthorized {
			t.Errorf("%s let a paired screen in with %d — that is an administrator's route",
				name, screen.Code)
		}

		if admin := do(t, h, c.method, c.path, c.body); admin.Code == http.StatusUnauthorized {
			t.Errorf("%s refused an administrator", name)
		}
	}
}

// The documents themselves are open, because a page is not a permission. What they ask for is not.
func TestTheDocumentsAreOpenAndTheDataIsNot(t *testing.T) {
	h, _, _ := brain(t)

	for _, path := range []string{"/", "/frame", "/player.js", "/console.js"} {
		if rec := do(t, h.anon(), "GET", path, nil); rec.Code != http.StatusOK {
			t.Errorf("GET %s to a stranger returned %d; the console cannot draw its own login "+
				"form if it cannot be loaded", path, rec.Code)
		}
	}
	// And the login form has to be able to ask whether anybody is signed in.
	rec := do(t, h.anon(), "GET", "/api/session", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("/api/session answered a stranger with %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "first_run") {
		t.Error("a brain nobody has ever signed into does not say so")
	}
}

// Signing in is against Immich's own accounts: there is no second set of passwords here.
func TestSigningInIsAgainstImmich(t *testing.T) {
	h, _, _ := brain(t)

	if rec := do(t, h.anon(), "POST", "/api/session", map[string]string{
		"email": "admin@example.invalid", "password": "wrong",
	}); rec.Code != http.StatusUnauthorized {
		t.Errorf("a wrong password returned %d", rec.Code)
	}
	if rec := do(t, h.anon(), "POST", "/api/session", map[string]string{
		"email": "nobody@example.invalid", "password": "correct horse",
	}); rec.Code != http.StatusUnauthorized {
		t.Errorf("an unknown account returned %d", rec.Code)
	}

	// A real account that does not administer the server is refused, and told why — that is not a
	// typo and retrying will not help.
	refused := do(t, h.anon(), "POST", "/api/session", map[string]string{
		"email": "somebody@example.invalid", "password": "also correct",
	})
	if refused.Code != http.StatusUnauthorized {
		t.Errorf("a non-admin account returned %d", refused.Code)
	}
	if !strings.Contains(refused.Body.String(), "administrator") {
		t.Errorf("a non-admin was not told why: %s", refused.Body.String())
	}

	welcomed := do(t, h.anon(), "POST", "/api/session", map[string]string{
		"email": "admin@example.invalid", "password": "correct horse",
	})
	if welcomed.Code != http.StatusOK {
		t.Fatalf("the administrator was refused: %d %s", welcomed.Code, welcomed.Body.String())
	}
	if cookie := welcomed.Result().Cookies(); len(cookie) == 0 || cookie[0].Name != sessionCookie {
		t.Fatal("signing in handed back no session")
	}
}

// The whole point of the code: a screen cannot let itself in, and a person cannot type a token
// into a television.
func TestPairingAScreen(t *testing.T) {
	h, _, _ := brain(t)

	started := decode[struct {
		Code       string `json:"code"`
		DeviceCode string `json:"device_code"`
	}](t, do(t, h.anon(), "POST", "/api/pair/start", map[string]string{"name": "kitchen"}))
	if started.Code == "" || started.DeviceCode == "" {
		t.Fatal("asking to be paired produced no code")
	}

	// Until somebody approves it, the screen is nobody.
	pending := decode[struct {
		Status string `json:"status"`
	}](t, do(t, h.anon(), "POST", "/api/pair/poll",
		map[string]string{"device_code": started.DeviceCode}))
	if pending.Status != "pending" {
		t.Fatalf("an unapproved screen polled %q", pending.Status)
	}

	// The console sees it waiting, so an administrator matches the code rather than typing it.
	waiting := decode[struct {
		Pending []struct {
			Code      string `json:"code"`
			Suggested string `json:"suggested"`
		} `json:"pending"`
	}](t, do(t, h, "GET", "/api/devices", nil))
	if len(waiting.Pending) != 1 || waiting.Pending[0].Code != started.Code {
		t.Fatalf("the console does not show the screen that is asking: %+v", waiting.Pending)
	}
	if waiting.Pending[0].Suggested != "kitchen" {
		t.Errorf("the screen's suggested name did not survive: %q", waiting.Pending[0].Suggested)
	}

	// A stranger cannot approve — that would make the code decoration.
	if rec := do(t, h.anon(), "POST", "/api/devices/approve",
		map[string]string{"code": started.Code}); rec.Code != http.StatusUnauthorized {
		t.Errorf("a stranger approved a pairing: %d", rec.Code)
	}

	if rec := do(t, h, "POST", "/api/devices/approve", map[string]string{
		"code": started.Code, "name": "kitchen screen",
	}); rec.Code != http.StatusOK {
		t.Fatalf("approving returned %d: %s", rec.Code, rec.Body.String())
	}

	collected := decode[struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}](t, do(t, h.anon(), "POST", "/api/pair/poll",
		map[string]string{"device_code": started.DeviceCode}))
	if collected.Status != "approved" || collected.Token == "" {
		t.Fatalf("an approved screen collected %+v", collected)
	}

	// And the token works, for a screen's things and not for an administrator's.
	paired := &harness{t: t, raw: h.raw, hist: h.hist,
		cookie: &http.Cookie{Name: deviceCookie, Value: collected.Token}}
	if rec := do(t, paired, "GET", "/api/next?n=1", nil); rec.Code != http.StatusOK {
		t.Errorf("a freshly paired screen cannot play: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, paired, "GET", "/api/settings", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("a paired screen can read the settings: %d", rec.Code)
	}

	// Collecting is once. A token that stays collectable is a token somebody else can collect.
	if rec := do(t, h.anon(), "POST", "/api/pair/poll",
		map[string]string{"device_code": started.DeviceCode}); rec.Code != http.StatusGone {
		t.Errorf("the same pairing was collectable twice: %d", rec.Code)
	}
}

// Throwing a screen out has to mean it stops playing, not that it stops appearing in a list.
func TestRevokingAScreenStopsIt(t *testing.T) {
	h, _, _ := brain(t)
	tv := h.screen("spare room")

	if rec := do(t, tv, "GET", "/api/next?n=1", nil); rec.Code != http.StatusOK {
		t.Fatalf("the screen never worked: %d", rec.Code)
	}

	listed := decode[struct {
		Devices []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"devices"`
	}](t, do(t, h, "GET", "/api/devices", nil))
	if len(listed.Devices) != 1 {
		t.Fatalf("%d screens listed", len(listed.Devices))
	}
	if listed.Devices[0].Name != "spare room" {
		t.Errorf("the screen is called %q", listed.Devices[0].Name)
	}

	if rec := do(t, h, "DELETE", "/api/devices/"+listed.Devices[0].ID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("revoking returned %d", rec.Code)
	}
	if rec := do(t, tv, "GET", "/api/next?n=1", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("a revoked screen is still playing: %d", rec.Code)
	}
}

// Which screen did something is answered by its token, not by what it says about itself. History
// is shared across the house, and "who threw this photograph out" is worth being able to answer.
func TestAScreenIsWhoItsTokenSaysItIs(t *testing.T) {
	h, _, _ := brain(t)

	if rec := do(t, h.screen("kitchen"), "POST", "/api/verdict", map[string]string{
		"asset_id": "trip-1", "verdict": "dislike", "device": "living-room",
	}); rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("a verdict returned %d: %s", rec.Code, rec.Body.String())
	}

	said := decode[[]struct {
		AssetID string `json:"asset_id"`
		Device  string `json:"device"`
	}](t, do(t, h, "GET", "/api/verdicts", nil))
	if len(said) != 1 {
		t.Fatalf("%d verdicts recorded", len(said))
	}
	if said[0].Device != "kitchen" {
		t.Errorf("the kitchen filed a verdict as %q", said[0].Device)
	}
}

// Guessing has to get slower. bcrypt is most of that defence; this is so it cannot be paid in
// parallel forever.
func TestPasswordGuessingIsRationed(t *testing.T) {
	h, _, _ := brain(t)

	wrong := map[string]string{"email": "admin@example.invalid", "password": "nope"}
	rationed := false
	for i := 0; i < throttleTries+3; i++ {
		if do(t, h.anon(), "POST", "/api/session", wrong).Code == http.StatusTooManyRequests {
			rationed = true
			break
		}
	}
	if !rationed {
		t.Errorf("more than %d attempts were allowed without slowing down", throttleTries)
	}
}
