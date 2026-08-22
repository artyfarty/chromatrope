package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"chromatrope/brain/internal/immich"
	"chromatrope/brain/internal/store"
)

// Who may do what.
//
// Three classes of route, and the difference between them is the whole authorisation model:
//
//   - **open** — the login form, the pairing handshake, and the static documents that contain
//     nothing. A page is not a permission; everything it then asks for is checked.
//   - **frame** — playing photographs, saying what was shown, acting on the widgets somebody put
//     on a frame. A paired screen, or an administrator (who can preview one).
//   - **admin** — everything that changes what the house sees, and everything that reveals the
//     library. Somebody who proved they administer the Immich server this brain reads.
//
// Before this, the whole surface was open and the authorisation model was the widget allowlist —
// which bounded what a *frame* could be made to do, and bounded nothing about who could ask. On a
// home network that was a defensible position right up until the console could turn the heating
// off.
//
// See docs/authorisation.md.

type routeClass int

const (
	classOpen routeClass = iota
	classFrame
	classAdmin
)

const (
	sessionCookie = "chromatrope_session"
	deviceCookie  = "chromatrope_device"
)

// caller is who is making this request. Both fields may be nil, which is the anonymous case.
type caller struct {
	admin  *store.Session
	device *store.Device
}

type callerKey struct{}

func callerOf(r *http.Request) caller {
	c, _ := r.Context().Value(callerKey{}).(caller)
	return c
}

// guard resolves who is asking and refuses anyone who may not.
func (s *Server) guard(class routeClass, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		who := s.whoIs(r)
		switch class {
		case classAdmin:
			if who.admin == nil {
				refuse(w, "sign in with an Immich administrator account")
				return
			}
		case classFrame:
			if who.admin == nil && who.device == nil {
				refuse(w, "this screen is not paired")
				return
			}
		}
		if who.device != nil {
			// Cheap, and it is what makes the devices list say something more useful than when the
			// screen was approved.
			if err := s.hist.SeenDevice(r.Context(), who.device.ID, time.Now()); err != nil {
				slog.Debug("touch device", "error", err)
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, who)))
	}
}

// whoIs reads whatever credentials the request carries. Never fails: an unreadable token is an
// anonymous request, and the class decides whether that is allowed.
func (s *Server) whoIs(r *http.Request) caller {
	var who caller
	now := time.Now()

	if token := cookieValue(r, sessionCookie); token != "" {
		if session, err := s.hist.Session(r.Context(), token, now); err == nil {
			who.admin = &session
		}
	}
	if token := deviceToken(r); token != "" {
		if device, err := s.hist.DeviceByToken(r.Context(), token); err == nil {
			who.device = &device
		}
	}
	return who
}

// deviceToken accepts the two shapes a screen can carry one in.
//
// A header for a native client, and a cookie for a browser — because a browser frame loads its
// photographs with <img>, and an <img> cannot be given a header. Deliberately not a query
// parameter: those end up in access logs and Referer headers, and this one lasts for years.
func deviceToken(r *http.Request) string {
	if header := r.Header.Get("Authorization"); strings.HasPrefix(header, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	}
	return cookieValue(r, deviceCookie)
}

func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

func refuse(w http.ResponseWriter, why string) {
	fail(w, http.StatusUnauthorized, errors.New(why))
}

// setCookie writes a long-lived credential.
//
// Not Secure, deliberately: this serves a television on a home network over plain HTTP, and a
// Secure cookie would simply never be sent. Behind a TLS terminator that is the wrong trade — see
// docs/authorisation.md, which says so where somebody putting one in front will read it.
func setCookie(w http.ResponseWriter, name, value string, life time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(life.Seconds()),
	})
}

func clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Path: "/", HttpOnly: true, MaxAge: -1})
}

// ---- signing in -----------------------------------------------------------

// session reports who is signed in, which is what tells the console whether to draw a login form.
func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	who := callerOf(r)
	if who.admin == nil {
		everSignedIn, err := s.hist.AnyAdminEver(r.Context())
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(map[string]any{
			"error": "not signed in",
			// A fresh install has never been signed into, and its console is a login screen for a
			// reason that may not be obvious to somebody who has just deployed it.
			"first_run": !everSignedIn,
		})
		return
	}
	ok(w, map[string]any{
		"user":       who.admin.Email,
		"name":       who.admin.Name,
		"expires_at": who.admin.Expires,
	})
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !s.attempts.allow(clientIP(r), time.Now()) {
		fail(w, http.StatusTooManyRequests,
			errors.New("too many attempts from this address; wait a few minutes"))
		return
	}

	user, err := s.src.Authenticate(r.Context(), body.Email, body.Password)
	switch {
	case errors.Is(err, immich.ErrBadCredentials):
		refuse(w, immich.ErrBadCredentials.Error())
		return
	case errors.Is(err, immich.ErrNotAdmin):
		refuse(w, immich.ErrNotAdmin.Error())
		return
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
		return
	}

	token, err := s.hist.StartSession(r.Context(), store.Session{
		UserID: user.ID, Email: user.Email, Name: user.Name,
	}, time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.attempts.forget(clientIP(r))
	setCookie(w, sessionCookie, token, store.SessionLife)
	slog.Info("signed in", "email", user.Email)
	ok(w, map[string]any{"user": user.Email, "name": user.Name})
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	if token := cookieValue(r, sessionCookie); token != "" {
		if err := s.hist.EndSession(r.Context(), token); err != nil {
			slog.Warn("end session", "error", err)
		}
	}
	clearCookie(w, sessionCookie)
	w.WriteHeader(http.StatusNoContent)
}

// ---- pairing --------------------------------------------------------------
//
// A screen cannot let itself in, and a person cannot type a token into a television. So the screen
// asks, shows a short code, and somebody who is already trusted matches that code in the console.
// The same shape as the device flow every television app uses to sign into a streaming service,
// for the same reason: the thing with the screen has no keyboard, and the thing with the keyboard
// has no screen in that room.

func (s *Server) pairStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	json.NewDecoder(r.Body).Decode(&body) // a nameless screen is fine; it gets called "screen"

	code, deviceCode, err := s.hist.StartPairing(
		r.Context(), strings.TrimSpace(body.Name), r.UserAgent(), time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	slog.Info("pairing requested", "code", code, "name", body.Name)
	ok(w, map[string]any{
		"code":        code,
		"device_code": deviceCode,
		"expires_in":  int(store.PairingLife.Seconds()),
		// How often to come back. Slow on purpose: nobody is watching the screen at the moment it
		// is approved, and a television polling every second for ten minutes is a television
		// making six hundred requests to save four seconds.
		"interval": 3,
	})
}

func (s *Server) pairPoll(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DeviceCode string `json:"device_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}

	token, pending, err := s.hist.CollectPairing(r.Context(), body.DeviceCode, time.Now())
	switch {
	case errors.Is(err, store.ErrNoPairing):
		// Expired, unknown, or already collected. All the same answer: start again.
		fail(w, http.StatusGone, errors.New("that pairing has expired; ask for a new code"))
		return
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if pending {
		ok(w, map[string]any{"status": "pending"})
		return
	}
	// The cookie is for a browser being a photo frame; the token in the body is for a native
	// client, which has no cookie jar. Both, because both exist.
	setCookie(w, deviceCookie, token, 10*365*24*time.Hour)
	ok(w, map[string]any{"status": "approved", "token": token})
}

// ---- the devices tab ------------------------------------------------------

func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	devices, err := s.hist.Devices(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	pending, err := s.hist.PendingPairings(r.Context(), time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}

	// What each screen last said it has to draw on, which is the other half of recognising it.
	s.screensMu.Lock()
	seen := map[string]screen{}
	for name, sc := range s.screens {
		seen[name] = sc
	}
	s.screensMu.Unlock()

	out := make([]map[string]any, 0, len(devices))
	for _, d := range devices {
		entry := map[string]any{
			"id": d.ID, "name": d.Name, "approved_by": d.ApprovedBy, "agent": d.Agent,
			"created_at": d.Created, "last_seen": d.LastSeen,
		}
		if sc, known := seen[d.Name]; known && sc.Width > 0 {
			entry["width"] = sc.Width
			entry["height"] = sc.Height
			entry["physical_width"] = int(float64(sc.Width) * sc.DPR)
			entry["physical_height"] = int(float64(sc.Height) * sc.DPR)
		}
		out = append(out, entry)
	}
	ok(w, map[string]any{"devices": out, "pending": pending})
}

func (s *Server) approvePairing(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	who := callerOf(r)

	device, err := s.hist.ApprovePairing(r.Context(), body.Code, strings.TrimSpace(body.Name),
		who.admin.Email, time.Now())
	switch {
	case errors.Is(err, store.ErrNoPairing):
		fail(w, http.StatusNotFound,
			errors.New("no screen is waiting with that code — it may have expired"))
		return
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
		return
	}
	slog.Info("screen paired", "name", device.Name, "by", who.admin.Email)
	ok(w, device)
}

func (s *Server) revokeDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.hist.RevokeDevice(r.Context(), id); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	slog.Info("screen revoked", "id", id, "by", callerOf(r).admin.Email)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) renameDevice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		fail(w, http.StatusBadRequest, errors.New("a screen needs a name"))
		return
	}
	if err := s.hist.RenameDevice(r.Context(), r.PathValue("id"), name); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- guessing at passwords ------------------------------------------------

// throttle slows down whoever is trying addresses and passwords.
//
// bcrypt already makes each attempt cost something, which is most of the defence; this is so that
// "something" cannot be paid in parallel forever. Per address, in memory, and forgotten on
// restart — proportionate to a service on a home network, and one fewer table.
type throttle struct {
	mu    sync.Mutex
	tries map[string][]time.Time
}

const (
	throttleWindow = 15 * time.Minute
	throttleTries  = 10
)

func newThrottle() *throttle { return &throttle{tries: map[string][]time.Time{}} }

func (t *throttle) allow(who string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	kept := t.tries[who][:0]
	for _, at := range t.tries[who] {
		if now.Sub(at) < throttleWindow {
			kept = append(kept, at)
		}
	}
	if len(kept) >= throttleTries {
		t.tries[who] = kept
		return false
	}
	t.tries[who] = append(kept, now)
	return true
}

// forget clears the count for an address that has just succeeded, so somebody who mistyped their
// password four times is not then rationed for a quarter of an hour.
func (t *throttle) forget(who string) {
	t.mu.Lock()
	delete(t.tries, who)
	t.mu.Unlock()
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
