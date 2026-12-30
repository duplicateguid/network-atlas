package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"

	"udit.ca/network-atlas/internal/hostsetup"
)

const (
	originHeader = "Origin"
	// fetchSiteHeader is how a browser says which site a request comes from.
	fetchSiteHeader = "Sec-Fetch-Site"
	jsonMediaType   = "application/json"
	// clientHeader marks a request as sent by a client of this server. A page of
	// another site cannot set it without a preflight, which is refused.
	clientHeader      = "X-Network-Atlas"
	clientHeaderValue = "1"

	// maxBody is the most bytes that the body of an edit may have.
	maxBody = 64 << 10
)

// requestError refuses a request. Its message is sent to the client.
type requestError struct {
	status  int
	message string
}

func (e *requestError) Error() string { return e.message }

var (
	errHost      = &requestError{http.StatusForbidden, "this host name is not served"}
	errRemote    = &requestError{http.StatusForbidden, "edits are accepted from this machine only"}
	errOrigin    = &requestError{http.StatusForbidden, "requests from other sites are refused"}
	errMediaType = &requestError{http.StatusUnsupportedMediaType, "the body must be " + jsonMediaType}
	errTooLarge  = &requestError{http.StatusRequestEntityTooLarge, "the body is too large"}
	errBody      = &requestError{http.StatusBadRequest, "the body is not the expected JSON"}
	errClient    = &requestError{http.StatusForbidden, "the " + clientHeader + " header is missing"}

	errNotApplied = &requestError{http.StatusInternalServerError, "the settings were saved but not applied"}
	errCLITimeout = &requestError{http.StatusGatewayTimeout, "the agent CLI did not answer in time"}
)

// servedNames are the hosts that a request may name, in lower case. They include
// the names in the certificates of internal/tls. The address
// that a connection arrives on is served too; see servesHost.
func servedNames(options Options) map[string]bool {
	names := map[string]bool{
		"localhost": true, hostsetup.LoopbackAddress: true, "::1": true, hostsetup.Hostname: true,
	}
	machine, _ := os.Hostname() // empty when unknown
	for _, name := range append([]string{machine, options.ListenAddress, options.BareHostname}, options.Hostnames...) {
		if name != "" {
			names[strings.ToLower(name)] = true
		}
	}
	return names
}

// guard refuses a request that another site may have caused. Every request must
// name a served host, which one from a site that pointed its own name at this
// server does not. A request that may change something must also come from this
// machine and from a page of this server, and carry only a small JSON body. A
// GET never needs an Origin, since browsers send none with their own site's.
func (h *handler) guard(w http.ResponseWriter, r *http.Request) error {
	if !h.servesHost(r) {
		return errHost
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return nil
	}
	if !fromLoopback(r) {
		return errRemote
	}
	if !sameOrigin(r) {
		return errOrigin
	}
	if r.ContentLength != 0 && !isJSON(r) {
		return errMediaType
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	return nil
}

// servesHost reports whether the Host of a request is served. An address that
// the connection arrived on is, so that a server on every interface can be
// reached by each of its addresses.
func (h *handler) servesHost(r *http.Request) bool {
	name := hostOf(r.Host)
	if h.names[name] {
		return true
	}
	named, err := netip.ParseAddr(name)
	if err != nil {
		return false
	}
	local, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if local == nil {
		return false
	}
	arrived, err := netip.ParseAddrPort(local.String())
	return err == nil && arrived.Addr().Unmap() == named.Unmap()
}

// hostOf is a Host header without its port and brackets, in lower case.
func hostOf(host string) string {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	} else if inner, found := strings.CutPrefix(host, "["); found {
		host = strings.TrimSuffix(inner, "]")
	}
	return strings.ToLower(host)
}

func fromLoopback(r *http.Request) bool {
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && remote.Addr().IsLoopback() // IPv4-mapped too
}

// sameOrigin reports whether a request names the origin that it is sent to,
// including its scheme and port, as the only Origin.
func sameOrigin(r *http.Request) bool {
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	origins := r.Header.Values(originHeader)
	return len(origins) == 1 && strings.EqualFold(origins[0], scheme+r.Host)
}

// fromThisSite reports whether nothing says that another site caused a request.
// It is for a GET that does work, which need not have an Origin. Browsers leave
// out Sec-Fetch-Site on plain HTTP to a host other than localhost, so it cannot
// show on its own that a request is this site's.
func fromThisSite(r *http.Request) bool {
	switch r.Header.Get(fetchSiteHeader) {
	case "", "same-origin", "none":
		return len(r.Header.Values(originHeader)) == 0 || sameOrigin(r)
	}
	return false
}

func isJSON(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get(contentTypeHeader))
	return err == nil && mediaType == jsonMediaType
}

// decode reads the body of a request, which must hold one JSON value that is not
// null, without unknown fields. The guard limits its size.
func decode[T any](r *http.Request) (T, error) {
	var value *T
	var none T
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&value)
	if err == nil && value != nil {
		if _, err = decoder.Token(); err == io.EOF {
			return *value, nil
		}
	}
	if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
		return none, errTooLarge
	}
	return none, errBody
}
