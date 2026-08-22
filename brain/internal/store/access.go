package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Who is allowed to do what.
//
// Two kinds of holder, and they are not the same kind of thing:
//
//   - a **session** belongs to a person who proved they are an administrator of the Immich server
//     this brain reads, and it can change everything;
//   - a **device** is a screen an administrator deliberately let in, and it can play photographs
//     and act on the widgets somebody put on a frame, and nothing else.
//
// Tokens are stored as SHA-256 digests rather than as themselves. They are bearer tokens with long
// lives, and a copy of this file — which sits next to a photo library on somebody's NAS — should
// not be a working set of keys. Hashing is enough here without a salt: these are 256 bits of
// randomness, so there is no dictionary to build.
//
// See docs/authorisation.md for the whole model, including what a stolen device token is worth.

// ErrNoAccess means the token is unknown, revoked or expired. Deliberately one error: telling a
// caller *which* is telling an attacker something.
var ErrNoAccess = errors.New("not authorised")

// ErrNoPairing means the code is unknown or has expired.
var ErrNoPairing = errors.New("no such pairing")

const accessSchema = `
-- A person who has proved they administer the Immich server.
CREATE TABLE IF NOT EXISTS session (
	token_hash TEXT    PRIMARY KEY,
	user_id    TEXT    NOT NULL,
	email      TEXT    NOT NULL,
	name       TEXT    NOT NULL,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS session_expiry_idx ON session(expires_at);

-- A screen an administrator let in.
--
-- The name is also what playback history calls it, which is why it is here rather than trusted
-- from the client: a screen that can choose what to call itself can choose to be another screen.
CREATE TABLE IF NOT EXISTS device (
	id          TEXT    PRIMARY KEY,
	token_hash  TEXT    NOT NULL UNIQUE,
	name        TEXT    NOT NULL,
	approved_by TEXT    NOT NULL,
	agent       TEXT    NOT NULL,
	created_at  INTEGER NOT NULL,
	last_seen   INTEGER NOT NULL
);

-- A screen asking to be let in.
--
-- Short-lived on purpose: a code left lying around is a code somebody else can be talked into
-- approving, and a television that has been sitting on a pairing screen for an hour has been
-- forgotten about rather than abandoned mid-setup.
CREATE TABLE IF NOT EXISTS pairing (
	code        TEXT    PRIMARY KEY,
	device_code TEXT    NOT NULL UNIQUE,
	suggested   TEXT    NOT NULL,
	agent       TEXT    NOT NULL,
	created_at  INTEGER NOT NULL,
	expires_at  INTEGER NOT NULL,
	device_id   TEXT    NOT NULL DEFAULT '',
	token       TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS pairing_expiry_idx ON pairing(expires_at);
`

// SessionLife is how long a console login lasts. Long enough not to be a nuisance on a machine
// somebody trusts, short enough that a laptop lost in a taxi stops being a way in.
const SessionLife = 30 * 24 * time.Hour

// PairingLife is how long a code shown on a screen is worth typing.
const PairingLife = 10 * time.Minute

// Session is a signed-in administrator.
type Session struct {
	UserID  string    `json:"user_id"`
	Email   string    `json:"email"`
	Name    string    `json:"name"`
	Created time.Time `json:"created_at"`
	Expires time.Time `json:"expires_at"`
}

// Device is a screen that has been let in.
type Device struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	ApprovedBy string    `json:"approved_by"`
	Agent      string    `json:"agent"`
	Created    time.Time `json:"created_at"`
	LastSeen   time.Time `json:"last_seen"`
}

// Pairing is a screen waiting to be let in.
type Pairing struct {
	Code      string    `json:"code"`
	Suggested string    `json:"suggested"`
	Agent     string    `json:"agent"`
	Created   time.Time `json:"created_at"`
	Expires   time.Time `json:"expires_at"`
	Approved  bool      `json:"approved"`
}

// ---- tokens ---------------------------------------------------------------

// newToken returns 256 bits of randomness, URL-safe. Long enough that guessing is not a strategy
// and that storing only its digest costs nothing in security.
func newToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// pairingCode is what a person reads off a television and types into a browser.
//
// The alphabet leaves out everything that is two things at once across a room: no O or 0, no I or
// 1, no S or 5. Eight characters from a 30-letter alphabet is about 39 bits, which is far more
// than a ten-minute window needs — the length is chosen for how it reads in two groups of four,
// not for its entropy.
const codeAlphabet = "ABCDEFGHJKLMNPQRTUVWXY2346789"

func newCode() (string, error) {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate code: %w", err)
	}
	out := make([]byte, 0, 9)
	for i, b := range raw {
		if i == 4 {
			out = append(out, '-')
		}
		out = append(out, codeAlphabet[int(b)%len(codeAlphabet)])
	}
	return string(out), nil
}

// NormaliseCode makes what somebody typed comparable with what was generated: case and the
// separator are decoration, and a person copying a code off a screen should not have to be careful.
func NormaliseCode(typed string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(typed)) {
		if strings.ContainsRune(codeAlphabet, r) {
			b.WriteRune(r)
		}
	}
	code := b.String()
	if len(code) == 8 {
		return code[:4] + "-" + code[4:]
	}
	return code
}

// ---- sessions -------------------------------------------------------------

// StartSession records a signed-in administrator and returns the token they hold.
func (s *Store) StartSession(ctx context.Context, user Session, now time.Time) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	expires := now.Add(SessionLife)
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO session (token_hash, user_id, email, name, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		tokenHash(token), user.UserID, user.Email, user.Name, now.Unix(), expires.Unix())
	if err != nil {
		return "", fmt.Errorf("start session: %w", err)
	}
	return token, nil
}

// Session returns who is holding this token, or ErrNoAccess.
func (s *Store) Session(ctx context.Context, token string, now time.Time) (Session, error) {
	if token == "" {
		return Session{}, ErrNoAccess
	}
	var out Session
	var created, expires int64
	err := s.db.QueryRowContext(ctx,
		`SELECT user_id, email, name, created_at, expires_at FROM session WHERE token_hash = ?`,
		tokenHash(token)).Scan(&out.UserID, &out.Email, &out.Name, &created, &expires)
	switch {
	case err == sql.ErrNoRows:
		return Session{}, ErrNoAccess
	case err != nil:
		return Session{}, fmt.Errorf("read session: %w", err)
	}
	if now.Unix() >= expires {
		return Session{}, ErrNoAccess
	}
	out.Created = time.Unix(created, 0)
	out.Expires = time.Unix(expires, 0)
	return out, nil
}

// EndSession forgets one token. Signing out has to mean something on the server, or it only means
// something on the machine somebody has already walked away from.
func (s *Store) EndSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM session WHERE token_hash = ?`, tokenHash(token))
	if err != nil {
		return fmt.Errorf("end session: %w", err)
	}
	return nil
}

// AnyAdminEver reports whether anybody has ever signed in.
//
// Not used to decide access — the brain is locked whether or not anyone has — but a fresh install
// that nobody has signed into yet is worth saying out loud, because its console is a login screen
// and the reason may not be obvious.
func (s *Store) AnyAdminEver(ctx context.Context) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM session`).Scan(&n); err != nil {
		return false, fmt.Errorf("count sessions: %w", err)
	}
	return n > 0, nil
}

// ---- devices --------------------------------------------------------------

// Devices lists every screen that has been let in, most recently seen first.
func (s *Store) Devices(ctx context.Context) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, approved_by, agent, created_at, last_seen
		 FROM device ORDER BY last_seen DESC, name`)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	defer rows.Close()

	out := []Device{}
	for rows.Next() {
		var d Device
		var created, seen int64
		if err := rows.Scan(&d.ID, &d.Name, &d.ApprovedBy, &d.Agent, &created, &seen); err != nil {
			return nil, fmt.Errorf("scan device: %w", err)
		}
		d.Created = time.Unix(created, 0)
		d.LastSeen = time.Unix(seen, 0)
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeviceByToken returns the screen holding this token, or ErrNoAccess.
func (s *Store) DeviceByToken(ctx context.Context, token string) (Device, error) {
	if token == "" {
		return Device{}, ErrNoAccess
	}
	var d Device
	var created, seen int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, approved_by, agent, created_at, last_seen FROM device WHERE token_hash = ?`,
		tokenHash(token)).Scan(&d.ID, &d.Name, &d.ApprovedBy, &d.Agent, &created, &seen)
	switch {
	case err == sql.ErrNoRows:
		return Device{}, ErrNoAccess
	case err != nil:
		return Device{}, fmt.Errorf("read device: %w", err)
	}
	d.Created = time.Unix(created, 0)
	d.LastSeen = time.Unix(seen, 0)
	return d, nil
}

// SeenDevice notes that a screen is still there. Cheap enough to call per request; it is what makes
// the devices list say something more useful than "approved in March".
func (s *Store) SeenDevice(ctx context.Context, id string, now time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE device SET last_seen = ? WHERE id = ?`, now.Unix(), id)
	if err != nil {
		return fmt.Errorf("touch device: %w", err)
	}
	return nil
}

// RevokeDevice throws a screen out. Its token stops working on the next request it makes.
func (s *Store) RevokeDevice(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM device WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("revoke device: %w", err)
	}
	return nil
}

// RenameDevice changes what a screen is called — which is also what history calls it.
func (s *Store) RenameDevice(ctx context.Context, id, name string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE device SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		return fmt.Errorf("rename device: %w", err)
	}
	return nil
}

// ---- pairing --------------------------------------------------------------

// StartPairing records a screen asking to be let in, and returns the code a person reads off it
// together with the device code it polls with.
func (s *Store) StartPairing(ctx context.Context, suggested, agent string, now time.Time) (
	code string, deviceCode string, err error,
) {
	if err := s.prunePairings(ctx, now); err != nil {
		return "", "", err
	}
	if code, err = newCode(); err != nil {
		return "", "", err
	}
	if deviceCode, err = newToken(); err != nil {
		return "", "", err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO pairing (code, device_code, suggested, agent, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		code, tokenHash(deviceCode), suggested, agent, now.Unix(),
		now.Add(PairingLife).Unix())
	if err != nil {
		return "", "", fmt.Errorf("start pairing: %w", err)
	}
	return code, deviceCode, nil
}

// PendingPairings lists the screens currently asking, so an administrator can approve the one whose
// code matches what is on the wall rather than typing it.
func (s *Store) PendingPairings(ctx context.Context, now time.Time) ([]Pairing, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, suggested, agent, created_at, expires_at, token != ''
		 FROM pairing WHERE expires_at > ? ORDER BY created_at`, now.Unix())
	if err != nil {
		return nil, fmt.Errorf("list pairings: %w", err)
	}
	defer rows.Close()

	out := []Pairing{}
	for rows.Next() {
		var p Pairing
		var created, expires int64
		if err := rows.Scan(&p.Code, &p.Suggested, &p.Agent, &created, &expires, &p.Approved); err != nil {
			return nil, fmt.Errorf("scan pairing: %w", err)
		}
		p.Created = time.Unix(created, 0)
		p.Expires = time.Unix(expires, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}

// ApprovePairing lets a screen in under a name an administrator chose, and mints the token the
// screen will collect on its next poll.
func (s *Store) ApprovePairing(ctx context.Context, code, name, approvedBy string, now time.Time) (
	Device, error,
) {
	code = NormaliseCode(code)

	var suggested, agent string
	var expires int64
	var already string
	err := s.db.QueryRowContext(ctx,
		`SELECT suggested, agent, expires_at, token FROM pairing WHERE code = ?`, code).
		Scan(&suggested, &agent, &expires, &already)
	switch {
	case err == sql.ErrNoRows:
		return Device{}, ErrNoPairing
	case err != nil:
		return Device{}, fmt.Errorf("read pairing: %w", err)
	}
	if now.Unix() >= expires {
		return Device{}, ErrNoPairing
	}
	if already != "" {
		// Approving twice would mint a second token and orphan the first, which is how a screen
		// ends up holding a key that stopped working for no reason it can see.
		return Device{}, ErrNoPairing
	}

	if name == "" {
		name = suggested
	}
	if name == "" {
		name = "screen"
	}

	token, err := newToken()
	if err != nil {
		return Device{}, err
	}
	id, err := newToken()
	if err != nil {
		return Device{}, err
	}
	id = id[:16]

	device := Device{
		ID: id, Name: name, ApprovedBy: approvedBy, Agent: agent,
		Created: now, LastSeen: now,
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Device{}, fmt.Errorf("approve pairing: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO device (id, token_hash, name, approved_by, agent, created_at, last_seen)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		device.ID, tokenHash(token), device.Name, device.ApprovedBy, device.Agent,
		now.Unix(), now.Unix()); err != nil {
		return Device{}, fmt.Errorf("create device: %w", err)
	}
	// The token is parked on the pairing row until the screen collects it. It is the only place it
	// exists in the clear, it is reachable only by whoever holds the matching device code, and it
	// is deleted the moment it is handed over.
	if _, err := tx.ExecContext(ctx,
		`UPDATE pairing SET token = ?, device_id = ? WHERE code = ?`, token, device.ID, code); err != nil {
		return Device{}, fmt.Errorf("mark pairing approved: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Device{}, fmt.Errorf("approve pairing: %w", err)
	}
	return device, nil
}

// CollectPairing is the screen asking whether it has been let in yet.
//
// Returns the token exactly once: a second poll with the same device code finds nothing, because a
// token that stays collectable is a token that can be collected by somebody else.
func (s *Store) CollectPairing(ctx context.Context, deviceCode string, now time.Time) (
	token string, pending bool, err error,
) {
	if deviceCode == "" {
		return "", false, ErrNoPairing
	}
	var code, stored string
	var expires int64
	err = s.db.QueryRowContext(ctx,
		`SELECT code, token, expires_at FROM pairing WHERE device_code = ?`,
		tokenHash(deviceCode)).Scan(&code, &stored, &expires)
	switch {
	case err == sql.ErrNoRows:
		return "", false, ErrNoPairing
	case err != nil:
		return "", false, fmt.Errorf("read pairing: %w", err)
	}
	if stored == "" {
		if now.Unix() >= expires {
			return "", false, ErrNoPairing
		}
		return "", true, nil
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM pairing WHERE code = ?`, code); err != nil {
		return "", false, fmt.Errorf("finish pairing: %w", err)
	}
	return stored, false, nil
}

// prunePairings drops codes nobody used. Called when a new one is minted, which is often enough:
// the table only ever holds screens that are being set up right now.
func (s *Store) prunePairings(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM pairing WHERE expires_at <= ?`, now.Unix())
	if err != nil {
		return fmt.Errorf("prune pairings: %w", err)
	}
	return nil
}
