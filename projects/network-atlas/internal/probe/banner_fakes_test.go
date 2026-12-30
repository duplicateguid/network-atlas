package probe

import (
	"context"
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	bannerSSH    = "SSH-2.0-ROSSSH"
	bannerServer = "Tasmota/14.2.0"
	bannerTitle  = "Living room"
	bannerPage   = "<html><title>" + bannerTitle + "</title></html>"
	// bannerSubject is the subject of the certificate of httptest.
	bannerSubject = "O=Acme Co"

	// bannerForever is a time limit that no test reaches.
	bannerForever = time.Hour
)

func testBanners(fake *fakeNet, timeout time.Duration) *Banners {
	banners := NewBanners(model.TierSweep)
	banners.dial, banners.timeout = fake.dial, timeout
	banners.now = func() time.Time { return testTime }
	return banners
}

// bannerTCP starts a responder that stands in for a port, and handles each
// connection before it hangs up.
func bannerTCP(t *testing.T, fake *fakeNet, port uint16, handle func(net.Conn)) {
	t.Helper()
	listener, err := net.Listen(networkTCP, loopback)
	if err != nil {
		t.Fatal(err)
	}
	fake.responder[port] = listener.Addr().String()
	var served sync.WaitGroup
	served.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			served.Go(func() {
				defer func() { _ = conn.Close() }()
				handle(conn)
			})
		}
	})
	t.Cleanup(func() {
		_ = listener.Close()
		served.Wait()
	})
}

// bannerSays writes some bytes and then waits for the prober to hang up.
func bannerSays(text string) func(net.Conn) {
	return func(conn net.Conn) {
		_, _ = io.WriteString(conn, text)
		_, _ = io.Copy(io.Discard, conn)
	}
}

// bannerFloods writes some bytes and then a filler until the prober hangs up.
func bannerFloods(text, filler string) func(net.Conn) {
	return func(conn net.Conn) {
		_, err := io.WriteString(conn, text)
		for err == nil {
			_, err = io.WriteString(conn, filler)
		}
	}
}

// bannerWeb starts a web server that stands in for a port.
func bannerWeb(t *testing.T, fake *fakeNet, port uint16, secure bool, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	if secure {
		server.StartTLS()
	} else {
		server.Start()
	}
	t.Cleanup(server.Close)
	fake.responder[port] = server.Listener.Addr().String()
}

// bannerTLS starts a web server with a TLS configuration that stands in for
// port 443. It does not log the handshakes that fail.
func bannerTLS(t *testing.T, fake *fakeNet, handler http.HandlerFunc, config *tls.Config) {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.TLS = config
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)
	fake.responder[443] = server.Listener.Addr().String()
}

// chunkReader returns one chunk for each read.
type chunkReader struct{ chunks []string }

func (r *chunkReader) Read(buffer []byte) (int, error) {
	if len(r.chunks) == 0 {
		return 0, io.EOF
	}
	count := copy(buffer, r.chunks[0])
	r.chunks = r.chunks[1:]
	return count, nil
}

func serveBannerPage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Server", bannerServer)
	_, _ = io.WriteString(w, bannerPage)
}

// bannerMeter counts the bytes that a prober reads from its connections.
type bannerMeter struct {
	dial func(ctx context.Context, network, address string) (net.Conn, error)
	read atomic.Int64
}

func meterBanners(banners *Banners) *bannerMeter {
	meter := &bannerMeter{dial: banners.dial}
	banners.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := meter.dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return &meteredConn{Conn: conn, read: &meter.read}, nil
	}
	return meter
}

type meteredConn struct {
	net.Conn
	read *atomic.Int64
}

func (c *meteredConn) Read(buffer []byte) (int, error) {
	count, err := c.Conn.Read(buffer)
	c.read.Add(int64(count))
	return count, err
}
