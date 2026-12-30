package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	eventsPath      = apiPrefix + "events"
	eventStreamType = "text/event-stream"

	// heartbeatEvery is how often a stream says that it is still there. It also
	// finds a client that is gone while nothing happens.
	heartbeatEvery = 20 * time.Second
	// eventWriteTimeout is how long a client may take to accept one event.
	eventWriteTimeout = 10 * time.Second
	// maxEventStreams is how many streams may be open at once. Each can stay
	// open forever and holds a buffer of events that wait for it.
	maxEventStreams = 64
)

// heartbeat is a comment, which a client ignores.
var heartbeat = []byte(":\n\n")

func (h *handler) eventRoutes(mux *http.ServeMux) {
	mux.HandleFunc(getRoute+eventsPath, h.events)
}

// events streams what the event bus carries until the client leaves or falls
// too far behind, or the server shuts down. A client that was dropped connects
// again and fetches what it missed. A request beyond maxEventStreams gets 503.
func (h *handler) events(w http.ResponseWriter, r *http.Request) {
	stream := eventStream{w: w, control: http.NewResponseController(w)}
	// Fails for a ResponseWriter that cannot set deadlines, which a stream needs.
	if err := stream.limitWrite(); err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set(contentTypeHeader, eventStreamType)
	if r.Method == http.MethodHead {
		return
	}
	select {
	case h.streamSlots <- struct{}{}:
		defer func() { <-h.streamSlots }()
	default:
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(h.streams, cancel)()
	// The end of the response is written after this returns, and must not wait
	// for a stalled client either.
	defer func() { _ = stream.limitWrite() }()

	// A client fetches the current state once the stream opens, so nothing
	// published from then on may be missed.
	events := h.backend.Events.Subscribe(ctx)
	if stream.send(heartbeat) != nil {
		return
	}
	h.follow(ctx, stream, events)
}

// follow sends events and heartbeats until ctx or the subscription ends, or
// the client no longer accepts them.
func (h *handler) follow(ctx context.Context, stream eventStream, events <-chan model.Event) {
	ticker := time.NewTicker(heartbeatEvery)
	defer ticker.Stop()
	for {
		message, open := h.nextMessage(ctx, events, ticker.C)
		if !open || stream.send(message) != nil {
			return
		}
	}
}

// nextMessage waits for what to send next. It reports false when the stream
// has ended.
func (h *handler) nextMessage(ctx context.Context, events <-chan model.Event, tick <-chan time.Time) ([]byte, bool) {
	select {
	case <-ctx.Done():
		return nil, false
	case <-tick:
		return heartbeat, true
	case event, open := <-events:
		if open {
			return h.eventMessage(event), true
		}
		if ctx.Err() == nil {
			h.log.Printf("%s: dropped a client that fell behind", eventsPath)
		}
		return nil, false
	}
}

// eventMessage is an event as the stream carries it. JSON has no line breaks
// of its own, so the event fits on one data line. A heartbeat takes the place
// of an event that cannot be encoded.
func (h *handler) eventMessage(event model.Event) []byte {
	data, err := json.Marshal(event)
	if err != nil {
		h.log.Printf("%s: encoding a %s event: %v", eventsPath, event.Type, err)
		return heartbeat
	}
	return fmt.Appendf(nil, "event: %s\ndata: %s\n\n", event.Type, data)
}

// eventStream writes to one client.
type eventStream struct {
	w       http.ResponseWriter
	control *http.ResponseController
}

// limitWrite replaces the write timeout of the server, which counts from the
// start of the request, with one that counts from now.
func (s eventStream) limitWrite() error {
	return s.control.SetWriteDeadline(time.Now().Add(eventWriteTimeout))
}

// send writes one message and lifts the write timeout until the next. Over
// HTTP/2 a deadline ends the stream even when nothing is being written.
func (s eventStream) send(message []byte) error {
	if err := s.limitWrite(); err != nil {
		return err
	}
	if _, err := s.w.Write(message); err != nil {
		return err
	}
	if err := s.control.Flush(); err != nil {
		return err
	}
	return s.control.SetWriteDeadline(time.Time{})
}
