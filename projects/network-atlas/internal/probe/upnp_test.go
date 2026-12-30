package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	upnpTestInterface = "eth-test"
	upnpTestCIDR      = "127.0.0.0/8"
	upnpTestType      = "urn:schemas-upnp-org:device:Printer:1"
	upnpTestXML       = `<?xml version="1.0"?>
<root xmlns="urn:schemas-upnp-org:device-1-0">
  <specVersion><major>1</major><minor>0</minor></specVersion>
  <device>
    <deviceType>` + upnpTestType + `</deviceType>
    <friendlyName>Hall &amp; Study
      Printer</friendlyName>
    <manufacturer>Example Corp</manufacturer>
    <modelName>Jet 5</modelName>
    <deviceList><device>
      <deviceType>urn:schemas-upnp-org:device:Embedded:1</deviceType>
      <friendlyName>Embedded</friendlyName>
    </device></deviceList>
  </device>
</root>`
)

var (
	upnpLoopback  = netip.MustParseAddr("127.0.0.1")
	upnpNeighbour = netip.MustParseAddr("127.0.0.2")
	upnpTestLink  = upnpLink{
		scope:  scope{prefix: netip.MustParsePrefix(upnpTestCIDR), iface: upnpTestInterface},
		source: upnpLoopback,
	}
	errUPnPTest = errors.New("no such socket")
)

type upnpDatagram struct {
	from netip.Addr
	text string
}

// upnpFakeConn hands out datagrams, then ends as a search does when its time is
// up, or with err.
type upnpFakeConn struct {
	datagrams []upnpDatagram
	err       error
	writeErr  error
	sent      []string
	sentTo    []netip.AddrPort
}

func (c *upnpFakeConn) WriteToUDPAddrPort(data []byte, to netip.AddrPort) (int, error) {
	c.sent, c.sentTo = append(c.sent, string(data)), append(c.sentTo, to)
	return len(data), c.writeErr
}

func (c *upnpFakeConn) ReadFromUDPAddrPort(data []byte) (int, netip.AddrPort, error) {
	if len(c.datagrams) == 0 {
		if c.err != nil {
			return 0, netip.AddrPort{}, c.err
		}
		return 0, netip.AddrPort{}, os.ErrDeadlineExceeded
	}
	next := c.datagrams[0]
	c.datagrams = c.datagrams[1:]
	return copy(data, next.text), netip.AddrPortFrom(next.from, upnpGroup.Port()), nil
}

func (c *upnpFakeConn) SetReadDeadline(time.Time) error { return nil }
func (c *upnpFakeConn) Close() error                    { return nil }

func upnpReply(location string) string {
	return "HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=1800\r\nLOCATION: " + location +
		"\r\nST: upnp:rootdevice\r\n\r\n"
}

// upnpTestProber takes the subnet for approved loopback, and never opens a
// socket for a search itself. Time is not short, so that a slow machine does not
// fail a test.
func upnpTestProber(conn upnpConn) *UPnP {
	p := NewUPnP(model.TierSweep)
	p.group = netip.AddrPort{}
	p.fetchDeadline = time.Minute
	p.scopes = func(subnets []model.Subnet) []scope {
		var scopes []scope
		for _, subnet := range subnets {
			scopes = append(scopes, scope{prefix: netip.MustParsePrefix(subnet.CIDR), iface: subnet.Interface})
		}
		return scopes
	}
	p.source = func(string, netip.Prefix) (netip.Addr, error) { return upnpLoopback, nil }
	p.listen = func(netip.Addr) (upnpConn, error) { return conn, nil }
	return p
}

func upnpTargets(cidrs ...string) model.ProbeTargets {
	var targets model.ProbeTargets
	for _, cidr := range cidrs {
		targets.Subnets = append(targets.Subnets, model.Subnet{
			CIDR: cidr, Interface: upnpTestInterface, Approved: true,
		})
	}
	return targets
}

func upnpServe(t *testing.T, handler http.HandlerFunc) (*httptest.Server, netip.AddrPort) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server, netip.MustParseAddrPort(server.Listener.Addr().String())
}

func upnpServeText(t *testing.T, text string) (*httptest.Server, netip.AddrPort) {
	t.Helper()
	return upnpServe(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(text)) })
}

func upnpFacts(seen model.Observation) map[model.Field]string {
	facts := map[model.Field]string{}
	for _, fact := range seen.Facts {
		facts[fact.Field] = fact.Value
	}
	return facts
}

// upnpServeAt is upnpServe on another loopback address.
func upnpServeAt(t *testing.T, address netip.Addr, handler http.HandlerFunc) (*httptest.Server, netip.AddrPort) {
	t.Helper()
	listener, err := net.Listen(networkTCP, netip.AddrPortFrom(address, 0).String())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(handler)
	_ = server.Listener.Close()
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	return server, netip.MustParseAddrPort(listener.Addr().String())
}

// TestUPnPReadsADevice runs a whole search over real loopback sockets.
func TestUPnPReadsADevice(t *testing.T) {
	server, _ := upnpServeText(t, upnpTestXML)
	device := listenUDP(t)
	searched := make(chan string, 1)
	go func() {
		buffer := make([]byte, upnpMaxReply)
		size, from, err := device.ReadFrom(buffer)
		if err != nil {
			return
		}
		searched <- string(buffer[:size])
		_, _ = device.WriteTo([]byte(upnpReply(server.URL+"/device.xml")), from)
	}()

	p := upnpTestProber(nil)
	p.listen = upnpListen
	p.group = device.LocalAddr().(*net.UDPAddr).AddrPort()
	p.window, p.limit = time.Minute, 1 // the one answer ends the search
	before := time.Now()
	seen, err := p.Probe(t.Context(), upnpTargets(upnpTestCIDR))
	if err != nil || len(seen) != 1 {
		t.Fatalf("Probe() = %v, %v; want one observation", seen, err)
	}
	if got := <-searched; got != upnpSearch {
		t.Errorf("searched with %q", got)
	}
	one := seen[0]
	at := one.ObservedAt
	if at.Before(before) || at.After(time.Now()) {
		t.Errorf("observed at %s", at)
	}
	fact := func(field model.Field, value, element string) model.Fact {
		return model.Fact{
			Field: field, Value: value, Source: model.SourceUPnP, Level: model.LevelStated, ObservedAt: at,
			Detail: "UPnP description " + element,
		}
	}
	want := model.Observation{
		Source: model.SourceUPnP, Tier: model.TierSweep, ObservedAt: at, Interface: upnpTestInterface,
		Addresses: []string{upnpLoopback.String()}, Reach: model.ReachAnswered,
		Facts: []model.Fact{
			fact(model.FieldName, "Hall & Study Printer", "friendlyName"),
			fact(model.FieldVendor, "Example Corp", "manufacturer"),
			fact(model.FieldModel, "Jet 5", "modelName"),
			fact(model.FieldUPnPType, upnpTestType, "deviceType"),
		},
		Evidence: &model.Evidence{
			Source: model.SourceUPnP, Tier: model.TierSweep, ObservedAt: at,
			Text: "location: " + server.URL + "/device.xml\nfriendlyName: Hall & Study Printer\n" +
				"manufacturer: Example Corp\nmodelName: Jet 5\ndeviceType: " + upnpTestType,
		},
	}
	if !reflect.DeepEqual(one, want) {
		t.Errorf("observation\n got %+v\nwant %+v", one, want)
	}
}

func TestUPnPProductionSettings(t *testing.T) {
	p := NewUPnP(model.TierSweep)
	if p.Name() != model.SourceUPnP {
		t.Errorf("Name() = %q", p.Name())
	}
	if p.group.String() != "239.255.255.250:1900" || p.window != 3*time.Second || p.fetchDeadline != 2*time.Second {
		t.Errorf("searches %s for %s, fetches for %s", p.group, p.window, p.fetchDeadline)
	}
	if _, err := p.source("network-atlas-no-such-interface", upnpTestLink.prefix); err == nil {
		t.Error("an unknown interface has an address")
	}
}

// A search that would leave the approved private subnets is never opened.
func TestUPnPSearchesOnlyApprovedPrivateSubnets(t *testing.T) {
	for name, subnet := range map[string]model.Subnet{
		"not approved": {CIDR: testCIDR},
		"public":       {CIDR: "192.0.2.0/24", Approved: true},
		"loopback":     {CIDR: upnpTestCIDR, Approved: true},
	} {
		t.Run(name, func(t *testing.T) {
			conn := &upnpFakeConn{}
			p := upnpTestProber(conn)
			p.scopes = NewUPnP(model.TierSweep).scopes
			seen, err := p.Probe(t.Context(), model.ProbeTargets{Subnets: []model.Subnet{subnet}})
			if len(seen) != 0 || err != nil || len(conn.sent) != 0 {
				t.Errorf("Probe() = %v, %v; sent %d", seen, err, len(conn.sent))
			}
		})
	}
}

func TestUPnPSendsOneSearchOnEachSubnet(t *testing.T) {
	conn := &upnpFakeConn{}
	p := upnpTestProber(conn)
	p.group = upnpGroup // the fake sends nothing
	seen, err := p.Probe(t.Context(), upnpTargets(upnpTestCIDR, "127.1.0.0/16"))
	if err != nil || len(seen) != 0 {
		t.Fatalf("Probe() = %v, %v", seen, err)
	}
	if want := []netip.AddrPort{upnpGroup, upnpGroup}; !reflect.DeepEqual(conn.sentTo, want) {
		t.Errorf("sent to %v, want %v", conn.sentTo, want)
	}
}

// A subnet that fails does not lose what it, or another one, found.
func TestUPnPKeepsWhatItFoundBesideAFailure(t *testing.T) {
	server, _ := upnpServeText(t, upnpTestXML)
	answer := []upnpDatagram{{upnpLoopback, upnpReply(server.URL)}}
	tests := map[string]struct {
		conn    *upnpFakeConn
		prepare func(p *UPnP)
		want    int
	}{
		"read":   {conn: &upnpFakeConn{datagrams: answer, err: errUPnPTest}, want: 1},
		"write":  {conn: &upnpFakeConn{datagrams: answer, writeErr: errUPnPTest}},
		"listen": {prepare: func(p *UPnP) { p.listen = func(netip.Addr) (upnpConn, error) { return nil, errUPnPTest } }},
		"source": {prepare: func(p *UPnP) {
			p.source = func(string, netip.Prefix) (netip.Addr, error) { return netip.Addr{}, errUPnPTest }
		}},
		"first of two": {want: 1, prepare: func(p *UPnP) {
			conns := []upnpConn{&upnpFakeConn{writeErr: errUPnPTest}, &upnpFakeConn{datagrams: answer}}
			p.listen = func(netip.Addr) (upnpConn, error) {
				next := conns[0]
				conns = conns[1:]
				return next, nil
			}
		}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			p := upnpTestProber(test.conn)
			targets := upnpTargets(upnpTestCIDR)
			if test.prepare != nil {
				test.prepare(p)
			}
			if name == "first of two" {
				targets = upnpTargets(upnpTestCIDR, upnpTestCIDR)
			}
			seen, err := p.Probe(t.Context(), targets)
			if !errors.Is(err, errUPnPTest) || !strings.Contains(err.Error(), upnpTestInterface) || len(seen) != test.want {
				t.Errorf("Probe() = %d observations, %v; want %d", len(seen), err, test.want)
			}
		})
	}
}

func TestUPnPStopsWhenTheContextEnds(t *testing.T) {
	t.Run("before", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		conn := &upnpFakeConn{}
		_, err := upnpTestProber(conn).Probe(ctx, upnpTargets(upnpTestCIDR))
		if !errors.Is(err, context.Canceled) || len(conn.sent) != 0 {
			t.Errorf("Probe() = %v, sent %d", err, len(conn.sent))
		}
	})

	t.Run("while waiting for answers", func(t *testing.T) {
		silent := listenUDP(t)
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			_, _, _ = silent.ReadFrom(make([]byte, upnpMaxReply))
			cancel()
		}()
		p := upnpTestProber(nil)
		p.listen, p.window = upnpListen, time.Hour
		p.group = silent.LocalAddr().(*net.UDPAddr).AddrPort()
		if _, err := p.Probe(ctx, upnpTargets(upnpTestCIDR)); !errors.Is(err, context.Canceled) {
			t.Errorf("Probe() = %v", err)
		}
	})

	t.Run("with a partial result", func(t *testing.T) {
		server, _ := upnpServeText(t, upnpTestXML)
		ctx, cancel := context.WithCancel(t.Context())
		conns := 0
		p := upnpTestProber(nil)
		p.listen = func(netip.Addr) (upnpConn, error) {
			conns++
			if conns == 2 {
				cancel()
			}
			return &upnpFakeConn{datagrams: []upnpDatagram{{upnpLoopback, upnpReply(server.URL)}}}, nil
		}
		seen, err := p.Probe(ctx, upnpTargets(upnpTestCIDR, upnpTestCIDR, upnpTestCIDR))
		if !errors.Is(err, context.Canceled) || len(seen) != 1 || conns != 2 {
			t.Errorf("Probe() = %d observations, %v after %d searches", len(seen), err, conns)
		}
	})
}

func TestUPnPSearchKeepsWhatItMayFetch(t *testing.T) {
	const good = "http://127.0.0.1:49152/a.xml"
	inside := netip.MustParsePrefix("127.0.0.0/30")
	outside := netip.MustParseAddr("127.0.0.9")
	conn := &upnpFakeConn{datagrams: []upnpDatagram{
		{outside, upnpReply("http://127.0.0.9/a.xml")},
		{outside, upnpReply(good)},
		{netip.MustParseAddr("127.0.0.0"), upnpReply("http://127.0.0.0/network.xml")},
		{netip.MustParseAddr("127.0.0.3"), upnpReply("http://127.0.0.3/broadcast.xml")},
		{upnpLoopback, "nonsense"},
		{upnpLoopback, strings.Repeat("x", 2*upnpMaxReply)},
		{upnpLoopback, upnpReply(good)},
		{upnpLoopback, upnpReply(good + "#again")},
		{netip.MustParseAddr("::ffff:127.0.0.2"), upnpReply("http://127.0.0.2/b.xml")},
	}}
	link := upnpLink{scope: scope{prefix: inside}, source: upnpLoopback}
	found, err := upnpTestProber(conn).search(t.Context(), link)
	want := []upnpLocation{
		{good, netip.AddrPortFrom(upnpLoopback, 49152)},
		{"http://127.0.0.2/b.xml", netip.AddrPortFrom(upnpNeighbour, upnpDefaultPort)},
	}
	if err != nil || !reflect.DeepEqual(found, want) {
		t.Errorf("search() = %v, %v; want %v", found, err, want)
	}
}

func TestUPnPSearchIsBounded(t *testing.T) {
	conn := &upnpFakeConn{}
	address := upnpLoopback
	for range upnpMaxDescriptions {
		for path := range upnpMaxPerAddress + 1 {
			conn.datagrams = append(conn.datagrams, upnpDatagram{
				address, upnpReply(fmt.Sprintf("http://%s/%d.xml", address, path)),
			})
		}
		address = address.Next()
	}
	found, err := upnpTestProber(conn).search(t.Context(), upnpTestLink)
	if err != nil || len(found) != upnpMaxDescriptions {
		t.Fatalf("search() = %d locations, %v", len(found), err)
	}
	perAddress := map[netip.Addr]int{}
	for _, location := range found {
		perAddress[location.host.Addr()]++
	}
	if len(perAddress) != upnpMaxDescriptions/upnpMaxPerAddress {
		t.Errorf("found %d addresses: %v", len(perAddress), perAddress)
	}
}

func TestUPnPListenNeedsALocalAddress(t *testing.T) {
	// An IPv6 address is never local to the IPv4 socket, whatever the machine
	// allows to be bound.
	if conn, err := upnpListen(netip.IPv6Loopback()); err == nil || conn != nil {
		t.Errorf("upnpListen() = %v, %v", conn, err)
	}
}

func TestUPnPSourceIsOnTheSubnet(t *testing.T) {
	ipNet := func(cidr string) net.Addr {
		address, network, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		return &net.IPNet{IP: address, Mask: network.Mask}
	}
	addresses := []net.Addr{&net.UnixAddr{Name: "none"}, ipNet("fe80::1/64"), ipNet("10.0.0.5/8"), ipNet(testHost + "/24")}
	source, err := upnpSourceIn(addresses, netip.MustParsePrefix(testCIDR))
	if err != nil || source != netip.MustParseAddr(testHost) {
		t.Errorf("upnpSourceIn() = %s, %v", source, err)
	}
	if source, err := upnpSourceIn(addresses, netip.MustParsePrefix("172.16.0.0/16")); err == nil {
		t.Errorf("upnpSourceIn() = %s for a subnet without an address", source)
	}
}
