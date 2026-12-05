package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/hostsetup"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/resources"
	localtls "github.com/duplicateguid/network-atlas/projects/network-atlas/internal/tls"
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
}

var (
	listenBareFn = net.Listen
	hostCheckFn  = hostsetup.Check
)

func Handler(dataRoot, version string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var content []byte
		contentType := ""
		switch r.URL.Path {
		case "/", "/network-map.html":
			content = resources.NetworkMap
			contentType = "text/html; charset=utf-8"
		case "/network-data/latest.json":
			var err error
			content, err = os.ReadFile(filepath.Join(dataRoot, "latest.json"))
			if err != nil {
				http.NotFound(w, r)
				return
			}
			contentType = "application/json; charset=utf-8"
		case "/api/health":
			content, _ = json.Marshal(map[string]string{"status": "ok", "service": "network-atlas", "version": version})
			content = append(content, '\n')
			contentType = "application/json; charset=utf-8"
		default:
			http.NotFound(w, r)
			return
		}
		header := w.Header()
		header.Set("Content-Type", contentType)
		header.Set("Content-Length", strconv.Itoa(len(content)))
		header.Set("Cache-Control", "no-store")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(content)
		}
	})
}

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
	httpServer := &http.Server{
		Handler:           Handler(options.DataRoot, options.Version),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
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
