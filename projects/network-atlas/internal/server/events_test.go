package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"udit.ca/network-atlas/internal/events"
	"udit.ca/network-atlas/internal/model"
)

// testServerHost is the name that the client of an in-memory server reaches.
const testServerHost = "example.com"

// protocols are the ones a browser reaches the server with: HTTP/2 when TLS is
// on, HTTP/1.1 otherwise.
var protocols = map[string]struct {
	url   string
	http2 bool
}{
	"HTTP/1.1": {url: "http://" + testServerHost + eventsPath},
	"HTTP/2.0": {url: "https://" + testServerHost + eventsPath, http2: true},
}

// streamServer is the real server on an in-memory network, in a synctest
// bubble, so that its timeouts and heartbeats run on a fake clock.
type streamServer struct {
	*httptest.Server
	bus *events.Bus
	// backend is what the handler reads, so a test can replace a part of it.
	backend *Backend
	log     *bytes.Buffer
	url     string
	// ended gets a value whenever a handler returns.
	ended chan struct{}
	// stall makes the client stop reading from its connections.
	stall context.CancelFunc
	// closed gets a value whenever the server closes a connection.
	closed chan struct{}
}

// connBuffer is how many bytes a connection takes that its client does not
// read.
const connBuffer = 4096

// stallingConn is a client's connection that stops reading once stalled ends,
// until it is closed.
type stallingConn struct {
	net.Conn
	stalled context.Context
	closed  context.Context
	close   context.CancelFunc
}

// newStallingConn also gives the in-memory conn a receive buffer that can fill
// up, as a real one does.
func newStallingConn(conn net.Conn, stalled context.Context) *stallingConn {
	conn.(interface{ SetReadBufferSize(int) }).SetReadBufferSize(connBuffer)
	c := &stallingConn{Conn: conn, stalled: stalled}
	c.closed, c.close = context.WithCancel(context.Background())
	return c
}

func (c *stallingConn) Read(data []byte) (int, error) {
	if c.stalled.Err() != nil {
		<-c.closed.Done()
	}
	return c.Conn.Read(data)
}

func (c *stallingConn) Close() error {
	c.close()
	return c.Conn.Close()
}

// forEachProtocol runs test in a bubble of its own for each protocol.
func forEachProtocol(t *testing.T, test func(*testing.T, *streamServer)) {
	for name, protocol := range protocols {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				server := newStreamServer(t, protocol.http2)
				server.url = protocol.url
				test(t, server)
			})
		})
	}
}

func newStreamServer(t *testing.T, http2 bool) *streamServer {
	t.Helper()
	// Room for every stream and the request beyond them, so no handler waits.
	const requests = 2 * maxEventStreams
	s := &streamServer{
		bus: events.New(), log: &bytes.Buffer{},
		ended: make(chan struct{}, requests), closed: make(chan struct{}, requests),
	}
	s.backend = &Backend{Events: s.bus}
	s.Server = httptest.NewTestServer(t, nil)
	s.Config = newHTTPServer(Options{Log: s.log, Backend: s.backend, Hostnames: []string{testServerHost}})
	s.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			s.closed <- struct{}{}
		}
	}
	handler := s.Config.Handler
	s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { s.ended <- struct{}{} }()
		handler.ServeHTTP(w, r)
	})
	s.EnableHTTP2 = http2

	var stalled context.Context
	stalled, s.stall = context.WithCancel(t.Context())
	transport := s.Client().Transport.(*http.Transport)
	dial, dialTLS := transport.DialContext, transport.DialTLSContext
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		return newStallingConn(conn, stalled), err
	}
	transport.DialTLSContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dialTLS(ctx, network, address)
		return tls.Client(newStallingConn(conn.(*tls.Conn).NetConn(), stalled), transport.TLSClientConfig), err
	}
	return s
}

// open starts a stream and reads the comment that it starts with.
func (s *streamServer) open(t *testing.T, ctx context.Context) (*http.Response, *bufio.Reader) {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := s.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	reader := bufio.NewReader(response.Body)
	expectMessage(t, reader, string(heartbeat))
	return response, reader
}

// nextMessage reads up to the empty line that ends a message.
func nextMessage(reader *bufio.Reader) (string, error) {
	var message strings.Builder
	for {
		line, err := reader.ReadString('\n')
		message.WriteString(line)
		if err != nil || line == "\n" {
			return message.String(), err
		}
	}
}

func expectMessage(t *testing.T, reader *bufio.Reader, want string) {
	t.Helper()
	if got, err := nextMessage(reader); err != nil || got != want {
		t.Fatalf("got message %q, %v; want %q", got, err, want)
	}
}

// expectEnd fails unless the stream ends in an orderly way.
func expectEnd(t *testing.T, reader *bufio.Reader) {
	t.Helper()
	if got, err := nextMessage(reader); got != "" || err != io.EOF {
		t.Fatalf("got %q, %v; want the end of the stream", got, err)
	}
}

func removed(id string) model.Event {
	return model.Event{Type: model.EventDeviceRemoved, DeviceID: id}
}

const removedMessage = "event: device-removed\ndata: {\"type\":\"device-removed\",\"at\":\"0001-01-01T00:00:00Z\",\"deviceId\":\"d1\"}\n\n"

// tooLarge is an event that does not fit in the buffers of a connection.
func tooLarge() model.Event { return removed(strings.Repeat("x", 1<<20)) }

func TestEventsStreamsTheFixture(t *testing.T) {
	var fixture struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(fixtureData(t), &fixture); err != nil || len(fixture.Events) == 0 {
		t.Fatalf("%d events in the fixture: %v", len(fixture.Events), err)
	}
	forEachProtocol(t, func(t *testing.T, server *streamServer) {
		response, reader := server.open(t, t.Context())
		if response.StatusCode != http.StatusOK || response.Header.Get(contentTypeHeader) != eventStreamType {
			t.Fatalf("got %s, content type %q", response.Status, response.Header.Get(contentTypeHeader))
		}
		if want := strings.TrimPrefix(t.Name(), "TestEventsStreamsTheFixture/"); response.Proto != want {
			t.Fatalf("got protocol %s, want %s", response.Proto, want)
		}
		for name, value := range securityHeaders {
			if got := response.Header.Get(name); got != value {
				t.Errorf("header %s is %q", name, got)
			}
		}
		for _, data := range fixture.Events {
			var event model.Event
			if err := json.Unmarshal(data, &event); err != nil {
				t.Fatal(err)
			}
			server.bus.Publish(event)
			message, err := nextMessage(reader)
			if err != nil {
				t.Fatal(err)
			}
			body, found := strings.CutPrefix(message, "event: "+string(event.Type)+"\ndata: ")
			if !found {
				t.Fatalf("got message %q", message)
			}
			if !reflect.DeepEqual(decoded(t, []byte(body)), decoded(t, data)) {
				t.Errorf("%s:\ngot  %s\nwant %s", event.Type, body, data)
			}
		}
	})
}

func TestEventsOutlivesTheServerTimeouts(t *testing.T) {
	forEachProtocol(t, func(t *testing.T, server *streamServer) {
		_, reader := server.open(t, t.Context())
		for range 10 {
			start := time.Now()
			expectMessage(t, reader, string(heartbeat))
			if waited := time.Since(start); waited != heartbeatEvery {
				t.Fatalf("a heartbeat after %s", waited)
			}
		}
		server.bus.Publish(removed("d1"))
		expectMessage(t, reader, removedMessage)
	})
}

func TestEventsEndsWhenTheClientLeaves(t *testing.T) {
	forEachProtocol(t, func(t *testing.T, server *streamServer) {
		ctx, cancel := context.WithCancel(t.Context())
		server.open(t, ctx)
		cancel()
		start := time.Now()
		<-server.ended
		if waited := time.Since(start); waited != 0 {
			t.Fatalf("the stream ended after %s", waited)
		}
	})
}

// tlsCloseTimeout is how long crypto/tls tries to say goodbye on a connection
// that it closes.
const tlsCloseTimeout = 5 * time.Second

func TestEventsEndsForAStalledClient(t *testing.T) {
	forEachProtocol(t, func(t *testing.T, server *streamServer) {
		server.open(t, t.Context())
		server.stall()
		start := time.Now()
		server.bus.Publish(tooLarge())
		<-server.ended
		if waited := time.Since(start); waited < eventWriteTimeout || waited > writeTimeout+tlsCloseTimeout {
			t.Fatalf("the stream ended after %s", waited)
		}
	})
}

func TestShutdownEndsTheStreams(t *testing.T) {
	forEachProtocol(t, func(t *testing.T, server *streamServer) {
		_, reader := server.open(t, t.Context())
		if err := server.Config.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		expectEnd(t, reader)
		if server.log.Len() != 0 {
			t.Fatalf("logged %s", server.log)
		}
	})
}

func TestShutdownCutsOffAStalledClient(t *testing.T) {
	forEachProtocol(t, func(t *testing.T, server *streamServer) {
		server.open(t, t.Context())
		server.stall()
		server.bus.Publish(tooLarge())
		synctest.Wait()
		start := time.Now()
		shutdown(server.Config)
		<-server.ended
		if waited := time.Since(start); waited != shutdownTimeout {
			t.Fatalf("shutting down took %s", waited)
		}
	})
}

func TestEventsRefusesTooManyStreams(t *testing.T) {
	forEachProtocol(t, func(t *testing.T, server *streamServer) {
		first, leave := context.WithCancel(t.Context())
		server.open(t, first)
		for range maxEventStreams - 1 {
			server.open(t, t.Context())
		}
		response, err := server.Client().Get(server.url)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("got %s", response.Status)
		}
		for name, value := range securityHeaders {
			if got := response.Header.Get(name); got != value {
				t.Errorf("header %s is %q", name, got)
			}
		}
		<-server.ended
		leave()
		<-server.ended
		server.open(t, t.Context())
	})
}

// handBus gives every subscriber the same channel, which the test sends on and
// closes itself.
type handBus struct {
	model.EventBus
	events chan model.Event
}

func (b handBus) Subscribe(context.Context) <-chan model.Event { return b.events }

// fillingEvent is an event whose chunk of an HTTP/1.1 response is exactly size
// bytes.
func fillingEvent(t *testing.T, size int) model.Event {
	t.Helper()
	handler := newHandler(Options{})
	// A chunk is its length in hex, the data, and two line breaks. The length
	// of a chunk of this size has three digits.
	const framing = len("fff\r\n\r\n")
	id := strings.Repeat("x", size-framing-len(handler.eventMessage(removed("x")))+1)
	return removed(id)
}

// The end of the response is written after the handler returns. A client whose
// connection is full then must not keep it open.
func TestEventsLimitsTheEndOfTheResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := newStreamServer(t, false)
		server.url = protocols["HTTP/1.1"].url
		bus := handBus{events: make(chan model.Event)}
		server.backend.Events = bus
		// The test reads nothing after the first message.
		server.open(t, t.Context())
		bus.events <- fillingEvent(t, connBuffer)
		synctest.Wait()

		start := time.Now()
		close(bus.events)
		<-server.ended
		select {
		case <-server.closed:
		case <-time.After(time.Minute):
			t.Fatal("the connection stayed open")
		}
		if waited := time.Since(start); waited != eventWriteTimeout {
			t.Fatalf("the connection closed after %s", waited)
		}
	})
}

// closedBus drops every subscriber at once.
type closedBus struct{ model.EventBus }

func (closedBus) Subscribe(context.Context) <-chan model.Event {
	events := make(chan model.Event)
	close(events)
	return events
}

func TestEventsEndsForAClientThatFellBehind(t *testing.T) {
	log := &bytes.Buffer{}
	server := httptest.NewTestServer(t, newHandler(Options{Log: log, Backend: &Backend{Events: closedBus{}}, Hostnames: []string{testServerHost}}))
	response, err := server.Client().Get(protocols["HTTP/1.1"].url)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	expectMessage(t, reader, string(heartbeat))
	expectEnd(t, reader)
	if !strings.Contains(log.String(), "fell behind") {
		t.Fatalf("logged %q", log)
	}
}

func TestEventsSkipsAnEventThatCannotBeEncoded(t *testing.T) {
	forEachProtocol(t, func(t *testing.T, server *streamServer) {
		_, reader := server.open(t, t.Context())
		server.bus.Publish(model.Event{Type: model.EventAIStatus, At: time.Date(10_000, 1, 1, 0, 0, 0, 0, time.UTC)})
		server.bus.Publish(removed("d1"))
		expectMessage(t, reader, string(heartbeat))
		expectMessage(t, reader, removedMessage)
		if !strings.Contains(server.log.String(), string(model.EventAIStatus)) {
			t.Fatalf("logged %q", server.log)
		}
	})
}

func TestEventsAnswersHeadWithoutAStream(t *testing.T) {
	forEachProtocol(t, func(t *testing.T, server *streamServer) {
		response, err := server.Client().Head(server.url)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK || response.Header.Get(contentTypeHeader) != eventStreamType {
			t.Fatalf("got %s, %v", response.Status, response.Header)
		}
		<-server.ended
	})
}

// A ResponseWriter that hides the connection cannot stream.
func TestEventsNeedsTheConnection(t *testing.T) {
	log := &bytes.Buffer{}
	recorder := serve(newHandler(Options{Log: log, Backend: &Backend{Events: events.New()}}), http.MethodGet, eventsPath)
	if recorder.Code != http.StatusInternalServerError || log.Len() == 0 {
		t.Fatalf("got %d, logged %q", recorder.Code, log)
	}
}

func TestServeEndsTheStreamsWhenItStops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	logged, log := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, Options{ListenAddress: "127.0.0.1", Log: log, Backend: &Backend{Events: events.New()}})
	}()
	line, err := bufio.NewReader(logged).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	address := strings.TrimSuffix(line[strings.Index(line, "http://"):], "/network-map.html\n")
	response, err := http.Get(address + eventsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	expectMessage(t, reader, string(heartbeat))
	cancel()
	expectEnd(t, reader)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
