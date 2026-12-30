package probe

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/netip"

	"udit.ca/network-atlas/internal/model"
)

const (
	sshDetail        = "SSH identification string"
	httpTitleDetail  = "HTTP title"
	httpServerDetail = "HTTP Server header"
	tlsSubjectDetail = "TLS certificate subject"

	// sshPrefix starts the identification string (RFC 4253, section 4.2).
	sshPrefix = "SSH-"
	// maxSSHLine is the longest line read whole from an SSH server. A longer
	// one is passed over.
	maxSSHLine = 512
)

// cappedConn is a connection that ends after a number of bytes were read.
type cappedConn struct {
	net.Conn
	left int
}

func (c *cappedConn) Read(buffer []byte) (int, error) {
	if c.left <= 0 {
		return 0, io.EOF
	}
	count, err := c.Conn.Read(buffer[:min(len(buffer), c.left)])
	c.left -= count
	return count, err
}

// readSSHBanner reads the identification string, which the server sends
// unasked, perhaps after other lines. Nothing is sent, so no login is attempted.
func readSSHBanner(_ context.Context, conn net.Conn, _ netip.AddrPort) []bannerText {
	reader := bufio.NewReaderSize(conn, maxSSHLine)
	// tail is set while the rest of a line that did not fit is passed over.
	tail := false
	for {
		line, err := reader.ReadSlice('\n')
		long := errors.Is(err, bufio.ErrBufferFull)
		if err != nil && !long {
			return nil
		}
		if !tail && !long && bytes.HasPrefix(line, []byte(sshPrefix)) {
			return []bannerText{{model.FieldSSHBanner, sshDetail, string(line)}}
		}
		tail = long
	}
}

// bannerTLSConfig accepts any certificate, version and cipher suite that can be
// spoken. The certificate is read to learn what the device calls itself, not to
// trust it. Devices on a home network sign their own, and are reached by
// address, so verification would hide nearly every subject. Old ones offer only
// old versions and suites, which protect poorly, but nothing is trusted and
// nothing secret is sent. What comes back is treated as hostile.
func bannerTLSConfig() *tls.Config {
	var suites []uint16
	for _, suite := range append(tls.CipherSuites(), tls.InsecureCipherSuites()...) {
		suites = append(suites, suite.ID)
	}
	return &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10, CipherSuites: suites}
}

// readTLSBanner reads the subject of the certificate, then the page over the
// same connection.
func readTLSBanner(ctx context.Context, conn net.Conn, to netip.AddrPort) []bannerText {
	secured := tls.Client(conn, bannerTLSConfig())
	err := secured.HandshakeContext(ctx)
	var texts []bannerText
	// A server that wants a certificate from us has shown its own by the time
	// the handshake fails.
	if certificates := secured.ConnectionState().PeerCertificates; len(certificates) > 0 {
		texts = append(texts, bannerText{model.FieldTLSSubject, tlsSubjectDetail, certificates[0].Subject.String()})
	}
	if err != nil {
		return texts
	}
	return append(texts, readHTTPBanner(ctx, secured, to)...)
}
