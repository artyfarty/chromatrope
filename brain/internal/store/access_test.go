package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// A session is a bearer token with a month on it, so it has to stop working when the month is up
// rather than when somebody remembers to sign out.
func TestASessionExpires(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

	token, err := s.StartSession(ctx, Session{UserID: "u1", Email: "a@b.invalid"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, token, now.Add(SessionLife-time.Hour)); err != nil {
		t.Errorf("a session inside its life was refused: %v", err)
	}
	if _, err := s.Session(ctx, token, now.Add(SessionLife+time.Second)); !errors.Is(err, ErrNoAccess) {
		t.Errorf("an expired session was accepted: %v", err)
	}
	// And signing out means something on the server, or it only means something on the machine
	// somebody has already walked away from.
	if err := s.EndSession(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, token, now); !errors.Is(err, ErrNoAccess) {
		t.Errorf("a signed-out session still works: %v", err)
	}
}

// The tokens are not stored. A copy of this file sits next to somebody's photo library on a NAS,
// and it should not also be a working set of keys.
func TestTokensAreNotStoredAsThemselves(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Now()

	token, err := s.StartSession(ctx, Session{UserID: "u1", Email: "a@b.invalid"}, now)
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := s.db.QueryRow(`SELECT token_hash FROM session`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == token {
		t.Error("the session token is in the database in the clear")
	}
	if stored != tokenHash(token) {
		t.Error("the stored value is not the token's digest")
	}
}

// A code left lying around is a code somebody can be talked into approving.
func TestAPairingCodeExpires(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

	code, deviceCode, err := s.StartPairing(ctx, "kitchen", "test", now)
	if err != nil {
		t.Fatal(err)
	}
	late := now.Add(PairingLife + time.Second)

	if _, err := s.ApprovePairing(ctx, code, "", "admin", late); !errors.Is(err, ErrNoPairing) {
		t.Errorf("an expired code was approved: %v", err)
	}
	if _, _, err := s.CollectPairing(ctx, deviceCode, late); !errors.Is(err, ErrNoPairing) {
		t.Errorf("an expired pairing was collected: %v", err)
	}
	// And it stops being offered to the console.
	pending, err := s.PendingPairings(ctx, late)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Errorf("%d expired pairings still waiting", len(pending))
	}
}

// A person reading eight characters off a television across a room should not have to be careful
// about case, or about whether the dash was part of it.
func TestACodeIsReadTheWayAPersonWouldTypeIt(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Now()

	code, _, err := s.StartPairing(ctx, "kitchen", "test", now)
	if err != nil {
		t.Fatal(err)
	}
	typed := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	if _, err := s.ApprovePairing(ctx, typed, "", "admin", now); err != nil {
		t.Errorf("%q typed as %q was not recognised: %v", code, typed, err)
	}

	// And the alphabet leaves out everything that is two things at once across a room.
	for _, bad := range []string{"O", "0", "I", "1", "S", "5", "Z"} {
		if strings.Contains(codeAlphabet, bad) {
			t.Errorf("the code alphabet contains %q, which is not one character across a room", bad)
		}
	}
}

// Approving twice would mint a second token and orphan the first, which is how a screen ends up
// holding a key that stopped working for no reason it can see.
func TestAPairingIsApprovedOnce(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Now()

	code, _, err := s.StartPairing(ctx, "kitchen", "test", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApprovePairing(ctx, code, "", "admin", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApprovePairing(ctx, code, "", "admin", now); !errors.Is(err, ErrNoPairing) {
		t.Errorf("the same code was approved twice: %v", err)
	}
}

// A screen's name is what shared playback history is keyed on, so an administrator gets to choose
// it — and the screen's own suggestion is only a suggestion.
func TestAnAdministratorNamesTheScreen(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	now := time.Now()

	code, deviceCode, err := s.StartPairing(ctx, "SHIELD-Android-TV", "test", now)
	if err != nil {
		t.Fatal(err)
	}
	device, err := s.ApprovePairing(ctx, code, "living room", "admin@example.invalid", now)
	if err != nil {
		t.Fatal(err)
	}
	if device.Name != "living room" {
		t.Errorf("the screen ended up called %q", device.Name)
	}
	if device.ApprovedBy != "admin@example.invalid" {
		t.Errorf("who let it in was recorded as %q", device.ApprovedBy)
	}

	token, _, err := s.CollectPairing(ctx, deviceCode, now)
	if err != nil {
		t.Fatal(err)
	}
	found, err := s.DeviceByToken(ctx, token)
	if err != nil {
		t.Fatalf("the collected token does not name a screen: %v", err)
	}
	if found.ID != device.ID {
		t.Error("the collected token names a different screen")
	}

	// Left unnamed, it keeps the name it suggested — better than "screen", and still an
	// administrator's decision to accept.
	code2, _, err := s.StartPairing(ctx, "kitchen tablet", "test", now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.ApprovePairing(ctx, code2, "", "admin@example.invalid", now)
	if err != nil {
		t.Fatal(err)
	}
	if second.Name != "kitchen tablet" {
		t.Errorf("an unnamed approval produced %q", second.Name)
	}
}
