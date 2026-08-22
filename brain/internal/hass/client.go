// Package hass reads and controls Home Assistant entities on behalf of the screens.
//
// The token lives here and only here: a television in a living room is a display, and giving it
// credentials that can turn the heating off is not a trade anyone would make deliberately.
//
// The transport is the REST API polled on an interval rather than the websocket bus. The brain
// watches the handful of entities somebody chose in the console — six, not six hundred — and for
// that the websocket's advantages are theoretical while its costs are not: an auth handshake, an
// application-level ping because a dead socket reports itself as open, subscription state to rebuild
// on every reconnect. Polling has one failure mode, it is "the value is a few seconds old", and it
// is visible on screen rather than silent. If a future widget needs sub-second feedback, or the
// watched set grows past a few dozen entities, that is the point at which this stops being true.
package hass

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Config points the brain at an instance. It is filled from the config package rather than parsed
// here: YAML shapes belong in one place, and this package is about talking to Home Assistant.
type Config struct {
	// BaseURL is the instance, e.g. https://home.example:8123.
	BaseURL string
	// Token is a long-lived access token. Home Assistant issues these per user, so create one for a
	// dedicated account whose permissions match what a photo frame should be able to do.
	Token string
	// InsecureTLS accepts a self-signed certificate. A home instance behind a private CA is the
	// common case; it is still opt-in.
	InsecureTLS bool
}

// State is one entity as Home Assistant reports it.
type State struct {
	EntityID    string         `json:"entity_id"`
	State       string         `json:"state"`
	Attributes  map[string]any `json:"attributes"`
	LastChanged time.Time      `json:"last_changed"`
}

// Client talks to one Home Assistant instance.
type Client struct {
	base  string
	token string
	http  *http.Client
}

// New builds a client. A zero configuration yields a client that reports itself unconfigured rather
// than one that fails on every call: Home Assistant is optional, and a deployment without it should
// simply show no entity widgets.
func New(cfg Config) *Client {
	transport := http.DefaultTransport
	if cfg.InsecureTLS {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
		transport = t
	}
	return &Client{
		base:  strings.TrimRight(cfg.BaseURL, "/"),
		token: cfg.Token,
		http: &http.Client{
			Transport: transport,
			// Long enough for an instance under load, short enough that a poll cannot outlive the
			// interval that scheduled it.
			Timeout: 10 * time.Second,
		},
	}
}

// Configured reports whether there is an instance to talk to at all.
func (c *Client) Configured() bool { return c != nil && c.base != "" && c.token != "" }

// State reads one entity.
func (c *Client) State(ctx context.Context, entityID string) (State, error) {
	var s State
	err := c.do(ctx, http.MethodGet, "/api/states/"+entityID, nil, &s)
	return s, err
}

// States reads every entity the instance knows about. Used only to populate the console's entity
// picker — the player's path reads named entities one at a time.
func (c *Client) States(ctx context.Context) ([]State, error) {
	var out []State
	err := c.do(ctx, http.MethodGet, "/api/states", nil, &out)
	return out, err
}

// CallService invokes a service, e.g. climate.set_temperature.
func (c *Client) CallService(ctx context.Context, domain, service string, data map[string]any) error {
	return c.do(ctx, http.MethodPost, "/api/services/"+domain+"/"+service, data, nil)
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	if !c.Configured() {
		return fmt.Errorf("home assistant is not configured")
	}

	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		// Deliberately without the response body: an authentication failure echoes back enough of
		// the request to put a token fragment in a log nobody thought was sensitive.
		return fmt.Errorf("%s %s: %s", method, path, res.Status)
	}
	if out == nil {
		io.Copy(io.Discard, res.Body)
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}
