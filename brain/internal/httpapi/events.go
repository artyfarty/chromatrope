package httpapi

import (
	"fmt"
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
	subscribers map[chan string]struct{}
}

func newBroker() *broker {
	return &broker{subscribers: map[chan string]struct{}{}}
}

// publish tells every connected screen that something changed. It never blocks: a screen too busy
// to read is a screen that will catch up on its next batch anyway, and one stuck client must not
// hold up a settings save.
func (b *broker) publish(kind string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subscribers {
		select {
		case ch <- kind:
		default:
		}
	}
}

func (b *broker) subscribe() chan string {
	ch := make(chan string, 4)
	b.mu.Lock()
	b.subscribers[ch] = struct{}{}
	b.mu.Unlock()
	return ch
}

func (b *broker) unsubscribe(ch chan string) {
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

	// Something has to cross the wire periodically, or a proxy or a sleeping network stack will
	// quietly drop a connection that has been silent for an hour.
	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case kind := <-ch:
			fmt.Fprintf(w, "event: %s\ndata: {}\n\n", kind)
			flusher.Flush()
		case <-keepalive.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}
