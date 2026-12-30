package probe

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	namesProber = "names"

	// queryTimeout is how long one query may take, from dialling to the reply.
	queryTimeout = time.Second
	// queriesAtOnce bounds the queries of one Probe that are in flight.
	queriesAtOnce = 32
	// maxNameBytes is the longest name a DNS message can carry.
	maxNameBytes = 253

	netbiosPort = 137
	llmnrPort   = 5355
	dnsPort     = 53

	netbiosDetail = "NetBIOS node status"
	llmnrDetail   = "LLMNR reverse lookup"
	dnsDetail     = "reverse DNS lookup through the gateway"
)

// Names asks each host for its name over NetBIOS and LLMNR, asks the gateway of
// its subnet by reverse DNS, and flags private MAC addresses. It is safe for
// concurrent use.
type Names struct {
	tier    model.Tier
	dial    func(ctx context.Context, network, address string) (net.Conn, error)
	timeout time.Duration
	atOnce  int
	now     func() time.Time
}

var _ model.Prober = (*Names)(nil)

// NewNames returns a Names whose observations belong to a tier.
func NewNames(tier model.Tier) *Names {
	return &Names{
		tier: tier, dial: (&net.Dialer{}).DialContext, timeout: queryTimeout, atOnce: queriesAtOnce, now: time.Now,
	}
}

// Name implements model.Prober.
func (n *Names) Name() string { return namesProber }

// Probe implements model.Prober. Names are stated facts when the host gave them
// and derived ones when the gateway did. Only an answer from the host itself
// shows that it is present.
func (n *Names) Probe(ctx context.Context, targets model.ProbeTargets) ([]model.Observation, error) {
	var result []model.Observation
	var queries []query
	for _, host := range scopedHosts(targets) {
		if seen, ok := privacyObservation(host, n.tier, n.now()); ok {
			result = append(result, seen)
		}
		queries = append(queries, n.queries(host)...)
	}
	result = append(result, n.run(ctx, queries)...)
	return result, ctx.Err()
}

// query is one question about one host.
type query struct {
	host   scopedHost
	source string
	detail string
	level  model.Level
	reach  model.Reach
	ask    func(ctx context.Context) string
}

func (n *Names) queries(host scopedHost) []query {
	queries := []query{
		{
			host: host, source: model.SourceNetBIOS, detail: netbiosDetail,
			level: model.LevelStated, reach: model.ReachAnswered,
			ask: func(ctx context.Context) string {
				return n.askNetBIOS(ctx, netip.AddrPortFrom(host.address, netbiosPort))
			},
		},
		{
			host: host, source: model.SourceLLMNR, detail: llmnrDetail,
			level: model.LevelStated, reach: model.ReachAnswered,
			ask: func(ctx context.Context) string {
				return n.askLLMNR(ctx, netip.AddrPortFrom(host.address, llmnrPort), host.address)
			},
		},
	}
	if gateway := host.scope.gateway; gateway.IsValid() {
		queries = append(queries, query{
			host: host, source: model.SourceDNS, detail: dnsDetail, level: model.LevelDerived,
			ask: func(ctx context.Context) string {
				return n.askDNS(ctx, netip.AddrPortFrom(gateway, dnsPort), host.address)
			},
		})
	}
	return queries
}

// run asks the queries, a bounded number at a time, and returns the answers in
// the order of the queries. It starts no more once ctx has ended.
func (n *Names) run(ctx context.Context, queries []query) []model.Observation {
	answers := make([]string, len(queries))
	times := make([]time.Time, len(queries))
	slots := make(chan struct{}, n.atOnce)
	var group sync.WaitGroup
	for index, one := range queries {
		if !acquire(ctx, slots) {
			break
		}
		group.Go(func() {
			defer func() { <-slots }()
			answers[index], times[index] = one.ask(ctx), n.now()
		})
	}
	group.Wait()
	var result []model.Observation
	for index, name := range answers {
		if name != "" {
			result = append(result, queries[index].observation(name, n.tier, times[index]))
		}
	}
	return result
}

// acquire takes a slot, or reports false when ctx has ended.
func acquire(ctx context.Context, slots chan<- struct{}) bool {
	if ctx.Err() != nil {
		return false
	}
	select {
	case slots <- struct{}{}:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

func (q query) observation(name string, tier model.Tier, at time.Time) model.Observation {
	seen := q.host.observation(q.source, tier, at)
	seen.Reach = q.reach
	seen.Facts = []model.Fact{{
		Field: model.FieldHostname, Value: name, Source: q.source, Level: q.level, ObservedAt: at, Detail: q.detail,
	}}
	seen.Evidence = &model.Evidence{
		Source: q.source, Tier: tier, ObservedAt: at,
		Text: q.detail + ": " + q.host.address.String() + " is " + name,
	}
	return seen
}

// observation is an empty observation of a host.
func (h scopedHost) observation(source string, tier model.Tier, at time.Time) model.Observation {
	return model.Observation{
		Source: source, Tier: tier, ObservedAt: at, Interface: h.iface, MAC: h.mac,
		Addresses: []string{h.address.String()},
	}
}
