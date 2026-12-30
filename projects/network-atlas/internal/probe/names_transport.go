package probe

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
)

const (
	networkUDP = "udp4"
	networkTCP = "tcp4"

	// maxDatagram bounds a UDP reply and maxStreamMessage a TCP one. A name
	// lookup needs far less than either.
	maxDatagram      = 1500
	maxStreamMessage = 4096
	// lengthBytes is the size of the length before a message on TCP.
	lengthBytes = 2
)

// readReply reads a reply. It reports false for a message that does not answer
// the request, and an empty name for an answer that gives none.
type readReply func(message []byte) (name string, ours bool)

// open connects within the query's time limit, which also closes the
// connection when it or ctx ends. The caller calls done.
func (n *Names) open(ctx context.Context, network string, to netip.AddrPort) (conn net.Conn, done func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, n.timeout)
	conn, err = n.dial(ctx, network, to.String())
	if err != nil {
		cancel()
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	return conn, func() {
		stop()
		cancel()
		_ = conn.Close()
	}, nil
}

// askUDP sends a request and waits for the reply to it. The socket is
// connected, so the kernel drops datagrams from any other address or port.
func (n *Names) askUDP(ctx context.Context, to netip.AddrPort, request []byte, read readReply) string {
	conn, done, err := n.open(ctx, networkUDP, to)
	if err != nil {
		return ""
	}
	defer done()
	if _, err := conn.Write(request); err != nil {
		return ""
	}
	buffer := make([]byte, maxDatagram)
	for {
		count, err := conn.Read(buffer)
		if err != nil {
			return ""
		}
		if name, ours := read(buffer[:count]); ours {
			return name
		}
	}
}

// askTCP sends one length prefixed request and reads one reply.
func (n *Names) askTCP(ctx context.Context, to netip.AddrPort, request []byte, read readReply) string {
	conn, done, err := n.open(ctx, networkTCP, to)
	if err != nil {
		return ""
	}
	defer done()
	framed := binary.BigEndian.AppendUint16(nil, uint16(len(request)))
	if _, err := conn.Write(append(framed, request...)); err != nil {
		return ""
	}
	var length [lengthBytes]byte
	if _, err := io.ReadFull(conn, length[:]); err != nil {
		return ""
	}
	size := int(binary.BigEndian.Uint16(length[:]))
	if size > maxStreamMessage {
		return ""
	}
	reply := make([]byte, size)
	if _, err := io.ReadFull(conn, reply); err != nil {
		return ""
	}
	name, _ := read(reply)
	return name
}
