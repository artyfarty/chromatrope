package httpapi

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// Screens have to be told when something changes.
//
// Without this a television only learns of a settings change when it asks for its next batch, which
// at a forty-five-second dwell is half an hour away — long enough that somebody adjusting the
// caption in the console would reasonably conclude it was broken.
//
// Server-sent events rather than websockets: the traffic is one-way, it is a handful of bytes an
// hour, and both a browser and an Android client reconnect automatically without anyone writing
// reconnection logic.
type broker struct {
	mu          sync.Mutex
	subscribers map[chan event]struct{}
}

// event is one notification. Most carry nothing — "your settings are stale, go and ask" — because
// what changed is small and the client has to re-read anyway. Widget values are the exception: they
// change every few seconds and are a few hundred bytes, so they travel in the event itself rather
// than provoking a round trip per change from every screen in the house.
type event struct {
	kind string
	data string
}

func newBroker() *broker {
	return &broker{subscribers: map[chan event]struct{}{}}
}

// publish tells every connected screen that something changed. It never blocks: a screen too busy
// to read is a screen that will catch up on its next batch anyway, and one stuck client must not
// hold up a settings save.
func (b *broker) publish(kind string) { b.send(event{kind: kind}) }

// publishData carries a payload with the notification.
func (b *broker) publishData(kind string, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		slog.Error("encode event", "kind", kind, "error", err)
		return
	}
	b.send(event{kind: kind, data: string(raw)})
}

func (b *broker) send(e event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subscribers {
		select {
		case ch <- e:
		default:
		}
	}
}

func (b *broker) subscribe() chan event {
	ch := make(chan event, 4)
	b.mu.Lock()
	b.subscribers[ch] = struct{}{}
	b.mu.Unlock()
	return ch
}

func (b *broker) unsubscribe(ch chan event) {
	b.mu.Lock()
	delete(b.subscribers, ch)
	b.mu.Unlock()
	close(ch)
}

// events streams change notifications until the client goes away.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// Tells a reconnecting client how long to wait, so a restarted brain does not get hammered.
	fmt.Fprint(w, "retry: 5000\n\n")
	flusher.Flush()

	ch := s.events_.subscribe()
	defer s.events_.unsubscribe(ch)

	// Which player this brain serves. A screen compares it with the one it is running and reloads
	// if they differ — and since the stream reconnects by itself after the brain restarts, that is
	// also how a deployed renderer reaches a television nobody is standing in front of.
	fmt.Fprintf(w, "event: hello\ndata: {\"renderer\":%q}\n\n", rendererVersion())
	flusher.Flush()

	// A screen that has just connected has no widget values at all, and waiting for the next change
	// would leave a thermostat blank for however long the room stays as it is. Open with the
	// current snapshot, so connecting and being up to date are the same act.
	if s.hass != nil {
		if raw, err := json.Marshal(s.hass.Snapshot()); err == nil {
			fmt.Fprintf(w, "event: widgets\ndata: %s\n\n", raw)
			flusher.Flush()
		}
	}

	// Something has to cross the wire periodically, or a proxy or a sleeping network stack will
	// quietly drop a connection that has been silent for an hour.
	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-ch:
			data := e.data
			if data == "" {
				data = "{}"
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.kind, data)
			flusher.Flush()
		case <-keepalive.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}
