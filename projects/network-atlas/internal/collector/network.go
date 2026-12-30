package collector

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	probeTimeout  = 180 * time.Second
	lookupTimeout = 2 * time.Second

	probesAtOnce  = 4
	lookupsAtOnce = 8

	toolProbe  = "nmap"
	toolLookup = "avahi-resolve-address"

	probePrefix = "nmap-"
	hostUp      = "Host is up"
)

// absentStates are the neighbour states of an address that did not answer. A
// probed subnet leaves many of them behind.
var absentStates = []string{"FAILED", "INCOMPLETE"}

var privateRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"),
}

// target is a subnet that may be probed.
type target struct {
	subnet model.Subnet
	prefix netip.Prefix
}

// addresses is how many hosts the subnet has room for.
func (t target) addresses() int {
	size := 1 << (32 - t.prefix.Bits())
	if size > 2 {
		size -= 2 // the network and broadcast addresses
	}
	return size
}

// connectedSubnets reads the subnets of this machine from the captured routes.
func connectedSubnets(directory string) ([]model.Subnet, error) {
	routes, err := os.ReadFile(filepath.Join(directory, captureConnectedRoutes+captureExtension))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var cidrs []string
	for _, line := range strings.Split(string(routes), "\n") {
		if fields := strings.Fields(line); len(fields) > 0 && fields[0][0] >= '0' && fields[0][0] <= '9' {
			cidrs = append(cidrs, fields[0])
		}
	}
	slices.Sort(cidrs)
	var subnets []model.Subnet
	for _, cidr := range slices.Compact(cidrs) {
		subnets = append(subnets, model.Subnet{CIDR: cidr})
	}
	return subnets, nil
}

// targets are the subnets of the run that are private, each once. In a sweep it
// leaves a note about the others.
func (r *run) targets() ([]target, error) {
	var result []target
	for _, subnet := range r.subnets {
		prefix, private := privateNetwork(subnet.CIDR)
		if !private {
			if err := r.note(subnet.CIDR, "Skipped non-private directly connected subnet: "+subnet.CIDR); err != nil {
				return nil, err
			}
			continue
		}
		if !slices.ContainsFunc(result, func(held target) bool { return held.prefix == prefix }) {
			result = append(result, target{subnet: subnet, prefix: prefix})
		}
	}
	if len(r.subnets) == 0 {
		return nil, r.note("discovery", r.noSubnets)
	}
	return result, nil
}

// note says in place of a scan why there is none.
func (r *run) note(about, text string) error {
	if !hostProbes.inAny(r.tiers) {
		return nil
	}
	return writeCapture(r.directory, probeName(about), text+"\n")
}

func probeName(cidr string) string { return probePrefix + strings.ReplaceAll(cidr, "/", "_") }

// privateNetwork returns the network that a CIDR names, if it is a private IPv4
// one.
func privateNetwork(cidr string) (netip.Prefix, bool) {
	network, err := netip.ParsePrefix(cidr)
	if err != nil {
		return netip.Prefix{}, false
	}
	return network.Masked(), slices.ContainsFunc(privateRanges, func(private netip.Prefix) bool {
		return private.Contains(network.Addr()) && network.Bits() >= private.Bits()
	})
}

// probe discovers the hosts on every target.
func (r *run) probe(ctx context.Context, targets []target) error {
	if !hostProbes.inAny(r.tiers) {
		return nil
	}
	if len(targets) == 0 {
		r.skip(hostProbes, r.noSubnets)
		return nil
	}
	if r.paused(hostProbes) {
		return nil
	}
	started := r.now()
	attempts, err := r.scan(ctx, targets)
	if err != nil || ctx.Err() != nil {
		return err
	}
	for index, tried := range attempts {
		if tried.status == model.CollectorOK {
			r.probed = append(r.probed, targets[index].subnet)
		}
	}
	tried := combine(targets, attempts)
	tried.started, tried.took = started, r.now().Sub(started)
	r.record(hostProbes, tried)
	return nil
}

// scan runs one host discovery for each target.
func (r *run) scan(ctx context.Context, targets []target) ([]attempt, error) {
	cidrs, total := make([]string, len(targets)), 0
	for index, one := range targets {
		cidrs[index] = one.prefix.String()
		total += one.addresses()
	}
	r.progress.update(func(p *model.ScanProgress) { p.Total, p.Target = total, strings.Join(cidrs, ", ") })
	attempts := make([]attempt, len(targets))
	err := parallel(ctx, len(targets), probesAtOnce, func(ctx context.Context, index int) error {
		tried, err := r.command(ctx, probeName(cidrs[index]), []string{
			toolProbe, "-sn", "-R", "--max-retries", "1", "--host-timeout", "10s", cidrs[index],
		}, probeTimeout)
		if err != nil || tried.status == "" {
			return err
		}
		attempts[index] = tried
		r.progress.update(func(p *model.ScanProgress) {
			p.Done += targets[index].addresses()
			p.Answered += hostsUp(tried.stdout)
		})
		return nil
	})
	return attempts, err
}

func hostsUp(output string) int {
	count := 0
	for line := range strings.Lines(output) {
		if strings.HasPrefix(line, hostUp) {
			count++
		}
	}
	return count
}

// combine makes one attempt of the scans of all targets. It counts as timed out
// only when every scan was, so that one unresponsive subnet does not pause the
// others.
func combine(targets []target, attempts []attempt) attempt {
	result := attempts[0]
	answered := 0
	var problems []string
	for index, tried := range attempts {
		answered += hostsUp(tried.stdout)
		if tried.status != model.CollectorOK {
			problems = append(problems, targets[index].prefix.String()+": "+tried.summary)
		}
		if tried.status != result.status {
			result.status = model.CollectorFailed
		}
		if tried.exitCode != nil && *tried.exitCode != 0 {
			result.exitCode = tried.exitCode
		}
	}
	if result.status != model.CollectorUnavailable {
		result.summary = strings.Join(append([]string{fmt.Sprintf("%d answered", answered)}, problems...), " · ")
	}
	return result
}

// browse lists the services on mDNS. It is left out when nothing may be asked.
func (r *run) browse(ctx context.Context, targets []target) error {
	if len(targets) == 0 && !r.connected && serviceBrowse.inAny(r.tiers) {
		r.skip(serviceBrowse.collector, r.noSubnets)
		return nil
	}
	_, err := r.capture(ctx, serviceBrowse)
	return err
}

// lookUpNames asks for the mDNS name of each neighbour on the targets.
func (r *run) lookUpNames(ctx context.Context, neighbours string, targets []target) error {
	if !nameLookups.inAny(r.tiers) {
		return nil
	}
	started := r.now()
	executable, err := r.commands.lookPath(toolLookup)
	if err != nil {
		r.record(nameLookups, unavailable(toolLookup, started))
		return writeCapture(r.directory, nameLookups.name, unavailableText(toolLookup))
	}
	if len(targets) == 0 {
		r.skip(nameLookups, r.noSubnets)
		return nil
	}
	addresses := neighbourAddresses(neighbours, targets)
	lookups := make([]lookup, len(addresses))
	// A lookup keeps its failure in its result.
	_ = parallel(ctx, len(addresses), lookupsAtOnce, func(ctx context.Context, index int) error {
		lookups[index] = r.lookUp(ctx, executable, addresses[index])
		return nil
	})
	if ctx.Err() != nil {
		return nil
	}
	var text strings.Builder
	for _, one := range lookups {
		text.WriteString(one.text)
	}
	if err := writeCapture(r.directory, nameLookups.name, text.String()); err != nil {
		return err
	}
	r.logf("Saved %s.txt (%d addresses)", nameLookups.name, len(addresses))
	tried := judgeLookups(lookups)
	tried.started, tried.took = started, r.now().Sub(started)
	r.record(nameLookups, tried)
	return nil
}

// lookup is the outcome of asking for one name.
type lookup struct {
	text   string
	status model.CollectorStatus
	named  bool
	said   string
}

func (r *run) lookUp(ctx context.Context, executable, address string) lookup {
	lookupCtx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	result := r.commands.run(lookupCtx, executable, address)
	status, code := judge(ctx, lookupCtx, result.exitCode)
	output := result.stdout + result.stderr
	if status == model.CollectorTimeout {
		output = timedOutText(lookupTimeout)
	}
	return lookup{
		text:   fmt.Sprintf("Address: %s\n%sExit status: %d\n\n", address, output, code),
		status: status, named: status == model.CollectorOK && strings.TrimSpace(result.stdout) != "",
		said: lastLine(result.stderr),
	}
}

// judgeLookups makes one attempt of all lookups. Most devices have no mDNS name
// and let a lookup time out, so that is no failure; only when every lookup was
// turned down is something wrong.
func judgeLookups(lookups []lookup) attempt {
	named, failed := 0, 0
	for _, one := range lookups {
		if one.named {
			named++
		}
		if one.status == model.CollectorFailed {
			failed++
		}
	}
	if failed > 0 && failed == len(lookups) {
		return attempt{status: model.CollectorFailed, summary: lookups[0].said}
	}
	return attempt{status: model.CollectorOK, summary: fmt.Sprintf("%d of %d named", named, len(lookups))}
}

// neighbourAddresses are the IPv4 addresses on the targets that the neighbour
// table does not call absent, in order.
func neighbourAddresses(neighbours string, targets []target) []string {
	var addresses []netip.Addr
	for _, line := range strings.Split(neighbours, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || slices.Contains(absentStates, fields[len(fields)-1]) {
			continue
		}
		address, err := netip.ParseAddr(fields[0])
		if err == nil && slices.ContainsFunc(targets, func(one target) bool { return one.prefix.Contains(address) }) {
			addresses = append(addresses, address)
		}
	}
	slices.SortFunc(addresses, netip.Addr.Compare)
	var result []string
	for _, address := range slices.Compact(addresses) {
		result = append(result, address.String())
	}
	return result
}
