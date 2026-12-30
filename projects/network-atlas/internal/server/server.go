package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/hostsetup"
	localtls "udit.ca/network-atlas/internal/tls"
)

const (
	writeTimeout    = 15 * time.Second
	shutdownTimeout = 5 * time.Second
)

type Options struct {
	DataRoot      string
	ListenAddress string
	Port          int
	Version       string
	TLSEnabled    bool
	TLSDir        string
	CertFile      string
	KeyFile       string
	BareHostname  string
	BarePort      int
	Log           io.Writer
	// Hostnames are further names that a request may use as its Host. Loopback,
	// "network-atlas", the name of this machine, ListenAddress, BareHostname
	// and the address that a connection arrives on are always served; any other
	// Host is refused.
	Hostnames []string
	// Backend is what the /api routes work with. Without it they are absent and the
	// snapshot is read from DataRoot.
	Backend *Backend
}

var (
	listenBareFn = net.Listen
	hostCheckFn  = hostsetup.Check
)

func Serve(ctx context.Context, options Options) error {
	log := options.Log
	if log == nil {
		log = io.Discard
	}
	address := net.JoinHostPort(options.ListenAddress, strconv.Itoa(options.Port))
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	certFile, keyFile := options.CertFile, options.KeyFile
	if options.TLSEnabled && certFile == "" {
		paths, err := localtls.EnsureCerts(options.TLSDir)
		if err != nil {
			_ = listener.Close()
			return fmt.Errorf("preparing TLS certificates: %w", err)
		}
		certFile, keyFile = paths.ServerCert, paths.ServerKey
	}
	httpServer := newHTTPServer(options)
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdown(httpServer)
	}()
	scheme := "http"
	if options.TLSEnabled {
		scheme = "https"
	}
	fmt.Fprintf(log, "Network Atlas serving at %s://%s/network-map.html\n", scheme, listener.Addr())
	if options.BareHostname != "" {
		startBareListener(httpServer, options, certFile, keyFile, scheme, log)
	}
	if options.TLSEnabled {
		err = httpServer.ServeTLS(listener, certFile, keyFile)
	} else {
		err = httpServer.Serve(listener)
	}
	if errors.Is(err, http.ErrServerClosed) {
		<-shutdownDone
		return nil
	}
	_ = listener.Close()
	return err
}

// newHTTPServer serves what options describe. Shutting it down ends the open
// event streams, which it would otherwise wait for.
func newHTTPServer(options Options) *http.Server {
	h := newHandler(options)
	httpServer := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       60 * time.Second,
		// An HTTP/2 write timeout ends a stream but not a connection that
		// accepts no bytes, which would keep the stream's handler waiting.
		HTTP2: &http.HTTP2Config{WriteByteTimeout: writeTimeout},
	}
	httpServer.RegisterOnShutdown(h.endStreams)
	return httpServer
}

// shutdown lets the requests in progress finish, and cuts off those that take
// longer than shutdownTimeout.
func shutdown(httpServer *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if httpServer.Shutdown(ctx) != nil {
		_ = httpServer.Close()
	}
}

func startBareListener(httpServer *http.Server, options Options, certFile, keyFile, scheme string, log io.Writer) {
	host := hostCheckFn()
	if !host.Ready() || options.BarePort == 0 || !servesLoopback(options.ListenAddress) {
		return
	}
	bareHost := net.JoinHostPort(options.BareHostname, strconv.Itoa(options.BarePort))
	if options.Port == options.BarePort {
		fmt.Fprintf(log, "Network Atlas also serving at %s://%s/network-map.html\n", scheme, bareHost)
		return
	}
	listener, err := listenBareFn("tcp", net.JoinHostPort(hostsetup.LoopbackAddress, strconv.Itoa(options.BarePort)))
	if err != nil {
		fmt.Fprintf(log, "Bare URL unavailable; could not bind port %d: %v\n", options.BarePort, err)
		return
	}
	fmt.Fprintf(log, "Network Atlas also serving at %s://%s/network-map.html\n", scheme, bareHost)
	go func() {
		var serveErr error
		if options.TLSEnabled {
			serveErr = httpServer.ServeTLS(listener, certFile, keyFile)
		} else {
			serveErr = httpServer.Serve(listener)
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			fmt.Fprintf(log, "Bare URL listener stopped: %v\n", serveErr)
		}
	}()
}

func servesLoopback(address string) bool {
	switch strings.TrimSpace(address) {
	case "", "0.0.0.0", "::", "[::]", "127.0.0.1", "localhost":
		return true
	}
	return false
}
