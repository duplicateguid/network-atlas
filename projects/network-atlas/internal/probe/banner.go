package probe

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	bannersProber = "banner"

	// bannerTimeout is how long one port may take, from dialling to the last
	// byte read.
	bannerTimeout = time.Second
	// bannersAtOnce bounds the connections of one Probe that are open.
	bannersAtOnce = 32
	// maxBannerBytes is the most that is read from one connection, counting the
	// TLS handshake, the headers and the body.
	maxBannerBytes = 64 << 10
	// maxBannerText is the longest value of a fact. SSH allows 255 bytes for an
	// identification string.
	maxBannerText = 255
)

// Banners reads what the well-known SSH and web ports of each host say about
// it. It makes one connection to each port, sends no credentials and follows no
// redirect. It is safe for concurrent use.
type Banners struct {
	tier    model.Tier
	dial    func(ctx context.Context, network, address string) (net.Conn, error)
	timeout time.Duration
	atOnce  int
	now     func() time.Time
}

var _ model.Prober = (*Banners)(nil)

// NewBanners returns a Banners whose observations belong to a tier.
func NewBanners(tier model.Tier) *Banners {
	return &Banners{
		tier: tier, dial: (&net.Dialer{}).DialContext, timeout: bannerTimeout, atOnce: bannersAtOnce, now: time.Now,
	}
}

// bannerPort is a port that may be connected to, and how to read it.
type bannerPort struct {
	number uint16
	read   bannerReader
}

// bannerReader reads what a connection to a port says. It keeps what it has
// when the connection fails or closes.
type bannerReader func(ctx context.Context, conn net.Conn, to netip.AddrPort) []bannerText

// bannerText is one thing that a port said.
type bannerText struct {
	field  model.Field
	detail string
	value  string
}

// bannerPorts is every port that is ever connected to.
func bannerPorts() []bannerPort {
	return []bannerPort{
		{22, readSSHBanner},
		{80, readHTTPBanner},
		{443, readTLSBanner},
		{8080, readHTTPBanner},
		{8443, readTLSBanner},
	}
}

// bannerReply is what came of connecting to one port of a host.
type bannerReply struct {
	host     scopedHost
	port     bannerPort
	accepted bool
	texts    []bannerText
	at       time.Time
}

// Name implements model.Prober.
func (b *Banners) Name() string { return bannersProber }

// Probe implements model.Prober. It returns one observation for each host that
// accepted a connection, which shows that it is present, with a stated fact for
// each thing that its ports said.
func (b *Banners) Probe(ctx context.Context, targets model.ProbeTargets) ([]model.Observation, error) {
	ports := bannerPorts()
	var replies []bannerReply
	for _, host := range scopedHosts(targets) {
		for _, port := range ports {
			replies = append(replies, bannerReply{host: host, port: port})
		}
	}
	b.run(ctx, replies)
	var result []model.Observation
	for first := 0; first < len(replies); first += len(ports) {
		if seen, ok := b.observation(replies[first : first+len(ports)]); ok {
			result = append(result, seen)
		}
	}
	return result, ctx.Err()
}

// run fills the replies, a bounded number at a time. It starts no more once ctx
// has ended.
func (b *Banners) run(ctx context.Context, replies []bannerReply) {
	slots := make(chan struct{}, b.atOnce)
	var group sync.WaitGroup
	for index := range replies {
		if !acquire(ctx, slots) {
			break
		}
		group.Go(func() {
			defer func() { <-slots }()
			b.connect(ctx, &replies[index])
		})
	}
	group.Wait()
}

// connect makes the one connection to a port. The time limit and ctx end it by
// closing the connection, which stops a read at once.
func (b *Banners) connect(ctx context.Context, reply *bannerReply) {
	ctx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	to := netip.AddrPortFrom(reply.host.address, reply.port.number)
	conn, err := b.dial(ctx, networkTCP, to.String())
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	reply.accepted = true
	reply.texts = reply.port.read(ctx, &cappedConn{Conn: conn, left: maxBannerBytes}, to)
	reply.at = b.now()
}

// observation joins the replies of one host. It reports false when no port
// accepted a connection.
func (b *Banners) observation(replies []bannerReply) (model.Observation, bool) {
	var at time.Time
	var facts []model.Fact
	var lines []string
	accepted := false
	for _, reply := range replies {
		if !reply.accepted {
			continue
		}
		accepted = true
		if reply.at.After(at) {
			at = reply.at
		}
		for _, text := range reply.texts {
			value := cleanText(text.value, maxBannerText)
			if value == "" {
				continue
			}
			facts = append(facts, model.Fact{
				Field: text.field, Value: value, Source: model.SourceBanner, Level: model.LevelStated,
				ObservedAt: reply.at, Port: int(reply.port.number), Detail: text.detail,
			})
			lines = append(lines, fmt.Sprintf("%s port %d, %s: %s",
				reply.host.address, reply.port.number, text.detail, value))
		}
	}
	if !accepted {
		return model.Observation{}, false
	}
	seen := replies[0].host.observation(model.SourceBanner, b.tier, at)
	seen.Reach = model.ReachAnswered
	seen.Facts = facts
	if len(lines) > 0 {
		// One text for all ports, as a device keeps one for each source.
		seen.Evidence = &model.Evidence{
			Source: model.SourceBanner, Tier: b.tier, ObservedAt: at, Text: strings.Join(lines, "\n"),
		}
	}
	return seen, true
}
