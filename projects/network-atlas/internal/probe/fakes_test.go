package probe

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	testCIDR    = "192.168.50.0/24"
	testGateway = "192.168.50.1"
	testHost    = "192.168.50.10"
	testIface   = "eth0"
	testMAC     = "00:00:5e:00:53:01"
	privateTest = "02:00:5e:00:53:01"
	testName    = "ESP-4F2A"
	llmnrName   = "laptop"
	dnsName     = "printer.lan"

	// patient is for queries that are answered, and brief for those that are
	// not, so that neither outcome depends on how fast the machine is.
	patient = 10 * time.Second
	brief   = 150 * time.Millisecond

	loopback = "127.0.0.1:0"
)

var testTime = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func testSubnet() model.Subnet {
	return model.Subnet{CIDR: testCIDR, Interface: testIface, Gateway: testGateway, Approved: true}
}

func targetsOf(subnets []model.Subnet, hosts ...model.ProbeHost) model.ProbeTargets {
	return model.ProbeTargets{Subnets: subnets, Hosts: hosts}
}

func host(address, mac string) model.ProbeHost {
	return model.ProbeHost{Address: netip.MustParseAddr(address), MAC: mac}
}

// fakeNet stands in for the network: it dials a loopback responder in place of
// each port, and records what was asked to be dialled. A port without a
// responder is refused, so nothing but loopback is ever contacted.
type fakeNet struct {
	mu        sync.Mutex
	responder map[uint16]string
	dialled   []string
	open      int
	most      int
}

func newFakeNet() *fakeNet { return &fakeNet{responder: map[uint16]string{}} }

func (f *fakeNet) dial(ctx context.Context, network, address string) (net.Conn, error) {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.dialled = append(f.dialled, network+" "+address)
	to, found := f.responder[uint16(number)]
	f.mu.Unlock()
	if !found {
		return nil, errors.New("nothing listens there")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, network, to)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.open++
	f.most = max(f.most, f.open)
	return &countedConn{Conn: conn, closed: sync.OnceFunc(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.open--
	})}, nil
}

func (f *fakeNet) attempts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	result := slices.Clone(f.dialled)
	slices.Sort(result)
	return result
}

type countedConn struct {
	net.Conn
	closed func()
}

func (c *countedConn) Close() error {
	c.closed()
	return c.Conn.Close()
}

// answer returns the replies to one request, none to stay silent.
type answer func(request []byte) [][]byte

// udp starts a responder that stands in for a UDP port.
func (f *fakeNet) udp(t *testing.T, port uint16, answers answer) {
	t.Helper()
	f.udpFrom(t, port, answers, false)
}

// udpFrom starts a responder that replies from its own port, or from another
// one when elsewhere is true.
func (f *fakeNet) udpFrom(t *testing.T, port uint16, answers answer, elsewhere bool) {
	t.Helper()
	listener := listenUDP(t)
	sender := listener
	if elsewhere {
		sender = listenUDP(t)
	}
	f.responder[port] = listener.LocalAddr().String()
	var served sync.WaitGroup
	served.Go(func() {
		buffer := make([]byte, maxDatagram)
		for {
			count, from, err := listener.ReadFrom(buffer)
			if err != nil {
				return
			}
			for _, reply := range answers(slices.Clone(buffer[:count])) {
				_, _ = sender.WriteTo(reply, from)
			}
		}
	})
	t.Cleanup(func() {
		_ = listener.Close()
		served.Wait()
	})
}

func listenUDP(t *testing.T) net.PacketConn {
	t.Helper()
	listener, err := net.ListenPacket(networkUDP, loopback)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

// tcp starts a responder that reads one length prefixed request per connection
// and writes what answers returns as it is, then waits for the caller to hang
// up.
func (f *fakeNet) tcp(t *testing.T, port uint16, answers func(request []byte) []byte) {
	t.Helper()
	listener, err := net.Listen(networkTCP, loopback)
	if err != nil {
		t.Fatal(err)
	}
	f.responder[port] = listener.Addr().String()
	var served sync.WaitGroup
	served.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			served.Go(func() { serveOne(conn, answers) })
		}
	})
	t.Cleanup(func() {
		_ = listener.Close()
		served.Wait()
	})
}

func serveOne(conn net.Conn, answers func([]byte) []byte) {
	defer func() { _ = conn.Close() }()
	var length [lengthBytes]byte
	if _, err := io.ReadFull(conn, length[:]); err != nil {
		return
	}
	request := make([]byte, binary.BigEndian.Uint16(length[:]))
	if _, err := io.ReadFull(conn, request); err != nil {
		return
	}
	if reply := answers(request); reply != nil {
		_, _ = conn.Write(reply)
		_, _ = io.Copy(io.Discard, conn)
	}
}

func framed(message []byte) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(message))), message...)
}

// reply builds a response: the header, the parts that follow it.
func reply(id, flags, questions, answers uint16, parts ...[]byte) []byte {
	var message []byte
	for _, value := range []uint16{id, flags, questions, answers, 0, 0} {
		message = binary.BigEndian.AppendUint16(message, value)
	}
	for _, part := range parts {
		message = append(message, part...)
	}
	return message
}

func words(values ...uint16) []byte {
	var result []byte
	for _, value := range values {
		result = binary.BigEndian.AppendUint16(result, value)
	}
	return result
}

// resource builds a record after its owner name.
func resource(owner []byte, kind, class uint16, data []byte) []byte {
	result := append(slices.Clone(owner), words(kind, class, 0, 30, uint16(len(data)))...)
	return append(result, data...)
}

// ptrReply answers a PTR query as a server would, pointing the owner of the
// record back at the question.
func ptrReply(request []byte, target string) []byte {
	id := binary.BigEndian.Uint16(request)
	question := request[headerLength:]
	owner := words(0xc000 | headerLength)
	return reply(id, flagResponse, 1, 1, question,
		resource(owner, typePTR, classIN, wireName(strings.Split(target, ".")...)))
}

type nodeEntry struct {
	name   string
	suffix byte
	flags  uint16
}

func nodeData(entries ...nodeEntry) []byte {
	data := []byte{byte(len(entries))}
	for _, entry := range entries {
		padded := entry.name + strings.Repeat(" ", nameLength)
		data = append(data, padded[:nameLength]...)
		data = append(data, entry.suffix)
		data = append(data, words(entry.flags)...)
	}
	// The statistics that follow the names are not read.
	return append(data, make([]byte, 46)...)
}

func nodeReply(request []byte, entries ...nodeEntry) []byte {
	id := binary.BigEndian.Uint16(request)
	return reply(id, flagResponse|0x0400, 0, 1,
		resource(wireName(anyName), typeNodeStatus, classIN, nodeData(entries...)))
}

// namedNet answers all three kinds of query.
func namedNet(t *testing.T) *fakeNet {
	t.Helper()
	fake := newFakeNet()
	fake.udp(t, netbiosPort, func(request []byte) [][]byte {
		return [][]byte{nodeReply(request, nodeEntry{name: testName, suffix: suffixHost})}
	})
	fake.tcp(t, llmnrPort, func(request []byte) []byte { return framed(ptrReply(request, llmnrName)) })
	fake.udp(t, dnsPort, func(request []byte) [][]byte { return [][]byte{ptrReply(request, dnsName)} })
	return fake
}

func testNames(fake *fakeNet, timeout time.Duration) *Names {
	names := NewNames(model.TierSweep)
	names.dial, names.timeout = fake.dial, timeout
	names.now = func() time.Time { return testTime }
	return names
}
