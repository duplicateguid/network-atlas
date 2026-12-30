package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	// upnpSearch asks every root device to answer within two seconds, the MX
	// header. upnpSearchWindow leaves the last ones a second to arrive.
	upnpSearch = "M-SEARCH * HTTP/1.1\r\n" +
		"HOST: 239.255.255.250:1900\r\n" +
		"MAN: \"ssdp:discover\"\r\n" +
		"MX: 2\r\n" +
		"ST: upnp:rootdevice\r\n\r\n"
	upnpSearchWindow = 3 * time.Second

	// upnpMaxReply is the size of the largest answer that is read whole.
	upnpMaxReply = 4 << 10
	// The limits on the descriptions of one subnet. One address has a limit of
	// its own, so that it cannot use up that of the others.
	upnpMaxDescriptions = 128
	upnpMaxPerAddress   = 8
	upnpMaxFetches      = 16
	upnpFetchDeadline   = 2 * time.Second
)

// upnpGroup is the SSDP multicast group, the one destination outside the
// approved subnets. The default hop limit of 1 keeps the search on the link.
var upnpGroup = netip.AddrPortFrom(netip.AddrFrom4([4]byte{239, 255, 255, 250}), 1900)

// UPnP reads what devices say about themselves in their UPnP description. It
// implements model.Prober.
type UPnP struct {
	tier          model.Tier
	group         netip.AddrPort
	window        time.Duration
	fetchDeadline time.Duration
	limit         int // descriptions of one subnet
	// The tests replace these, since a real subnet cannot be on loopback.
	scopes func(subnets []model.Subnet) []scope
	source func(name string, subnet netip.Prefix) (netip.Addr, error)
	listen func(source netip.Addr) (upnpConn, error)
}

// upnpConn is the part of a net.UDPConn that a search needs.
type upnpConn interface {
	WriteToUDPAddrPort(data []byte, to netip.AddrPort) (int, error)
	ReadFromUDPAddrPort(data []byte) (int, netip.AddrPort, error)
	SetReadDeadline(at time.Time) error
	Close() error
}

// upnpLink is a subnet with the address that this machine has on it.
type upnpLink struct {
	scope
	source netip.Addr
}

var _ model.Prober = (*UPnP)(nil)

// NewUPnP returns a UPnP whose observations belong to a tier.
func NewUPnP(tier model.Tier) *UPnP {
	return &UPnP{
		tier:          tier,
		group:         upnpGroup,
		window:        upnpSearchWindow,
		fetchDeadline: upnpFetchDeadline,
		limit:         upnpMaxDescriptions,
		scopes:        approvedScopes,
		source:        upnpInterfaceSource,
		listen:        upnpListen,
	}
}

// Name implements model.Prober.
func (*UPnP) Name() string { return model.SourceUPnP }

// Probe implements model.Prober. It sends one search on each approved subnet,
// and reads the descriptions that the devices there answer with. A subnet that
// cannot be searched is an error, which does not keep it from the others.
func (p *UPnP) Probe(ctx context.Context, targets model.ProbeTargets) ([]model.Observation, error) {
	var result []model.Observation
	var failures []error
	for _, subnet := range p.scopes(targets.Subnets) {
		if ctx.Err() != nil {
			break
		}
		seen, err := p.probeSubnet(ctx, subnet)
		result = append(result, seen...)
		if err != nil {
			failures = append(failures, fmt.Errorf("searching %s on %s: %w", subnet.prefix, subnet.iface, err))
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return result, errors.Join(failures...)
}

func (p *UPnP) probeSubnet(ctx context.Context, target scope) ([]model.Observation, error) {
	source, err := p.source(target.iface, target.prefix)
	if err != nil {
		return nil, err
	}
	link := upnpLink{scope: target, source: source}
	// One time for the whole subnet: of two values that a device with two
	// addresses states at once, identity keeps the same one whatever the order.
	at := time.Now()
	locations, err := p.search(ctx, link)
	return p.describe(ctx, link, locations, at), err
}

// search asks for root devices, and returns where the descriptions of those
// that answered are. With an error it returns those found before it.
func (p *UPnP) search(ctx context.Context, link upnpLink) ([]upnpLocation, error) {
	conn, err := p.listen(link.source)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetReadDeadline(time.Now().Add(p.window)); err != nil {
		return nil, err
	}
	// A deadline in the past ends a read that is waiting.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetReadDeadline(time.Unix(1, 0)) })
	defer stop()
	if _, err := conn.WriteToUDPAddrPort([]byte(upnpSearch), p.group); err != nil {
		return nil, err
	}

	found := upnpLocations{perAddress: map[netip.Addr]int{}, seen: map[string]bool{}}
	buffer := make([]byte, upnpMaxReply)
	for len(found.list) < p.limit && ctx.Err() == nil {
		size, from, err := conn.ReadFromUDPAddrPort(buffer)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			break
		}
		if err != nil {
			return found.list, err
		}
		responder := from.Addr().Unmap()
		if !link.holds(responder) {
			continue
		}
		if location, ok := parseUPnPReply(buffer[:size], responder); ok {
			found.add(location)
		}
	}
	return found.list, nil
}

// upnpLocations collects locations, each once, and of one address only the
// first upnpMaxPerAddress that answer.
type upnpLocations struct {
	list       []upnpLocation
	perAddress map[netip.Addr]int
	seen       map[string]bool
}

func (l *upnpLocations) add(location upnpLocation) {
	address := location.host.Addr()
	if l.seen[location.url] || l.perAddress[address] >= upnpMaxPerAddress {
		return
	}
	l.seen[location.url] = true
	l.perAddress[address]++
	l.list = append(l.list, location)
}

// describe fetches the descriptions, a few at a time, and returns what each
// address says. One that cannot be had, or says nothing, is left out.
func (p *UPnP) describe(
	ctx context.Context, link upnpLink, locations []upnpLocation, at time.Time,
) []model.Observation {
	fetched := make([]*upnpDescribed, len(locations))
	slots := make(chan struct{}, upnpMaxFetches)
	var fetches sync.WaitGroup
	for index, location := range locations {
		if !acquire(ctx, slots) {
			break
		}
		fetches.Go(func() {
			defer func() { <-slots }()
			description, err := p.fetch(ctx, link, location)
			if err != nil {
				return
			}
			if said, ok := description.described(location); ok {
				fetched[index] = &said
			}
		})
	}
	fetches.Wait()

	var described []upnpDescribed
	for _, said := range fetched {
		if said != nil {
			described = append(described, *said)
		}
	}
	return upnpObservations(link.iface, described, p.tier, at)
}

// upnpListen opens the socket of a search. Linux sends multicast from the
// interface that holds the address a socket is bound to.
func upnpListen(source netip.Addr) (upnpConn, error) {
	conn, err := net.ListenUDP(networkUDP, net.UDPAddrFromAddrPort(netip.AddrPortFrom(source, 0)))
	if err != nil {
		return nil, err // not a nil *net.UDPConn in the interface
	}
	return conn, nil
}

func upnpInterfaceSource(name string, subnet netip.Prefix) (netip.Addr, error) {
	link, err := net.InterfaceByName(name)
	if err != nil {
		return netip.Addr{}, err
	}
	addresses, err := link.Addrs()
	if err != nil {
		return netip.Addr{}, err
	}
	return upnpSourceIn(addresses, subnet)
}

// upnpSourceIn picks the address that is on the subnet.
func upnpSourceIn(addresses []net.Addr, subnet netip.Prefix) (netip.Addr, error) {
	for _, address := range addresses {
		if held, err := netip.ParsePrefix(address.String()); err == nil && subnet.Contains(held.Addr()) {
			return held.Addr(), nil
		}
	}
	return netip.Addr{}, fmt.Errorf("the interface has no address in %s", subnet)
}
