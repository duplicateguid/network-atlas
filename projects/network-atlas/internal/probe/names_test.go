package probe

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"udit.ca/network-atlas/internal/model"
)

func TestNewNames(t *testing.T) {
	names := NewNames(model.TierInventory)
	if names.Name() != "names" || names.tier != model.TierInventory {
		t.Errorf("name %q, tier %q", names.Name(), names.tier)
	}
	if names.timeout != queryTimeout || names.atOnce != queriesAtOnce || names.dial == nil || names.now == nil {
		t.Errorf("unexpected defaults: %+v", names)
	}
}

// wanted is what one observation should say.
type wanted struct {
	source string
	field  model.Field
	value  string
	level  model.Level
	reach  model.Reach
}

func TestProbeNamesAHost(t *testing.T) {
	fake := namedNet(t)
	got, err := testNames(fake, patient).Probe(context.Background(),
		targetsOf([]model.Subnet{testSubnet()}, host(testHost, testMAC)))
	if err != nil {
		t.Fatal(err)
	}
	want := []wanted{
		{model.SourceMACPrefix, model.FieldPrivateMAC, "false", model.LevelDerived, ""},
		{model.SourceNetBIOS, model.FieldHostname, testName, model.LevelStated, model.ReachAnswered},
		{model.SourceLLMNR, model.FieldHostname, llmnrName, model.LevelStated, model.ReachAnswered},
		{model.SourceDNS, model.FieldHostname, dnsName, model.LevelDerived, ""},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d observations: %+v", len(got), got)
	}
	for index, one := range got {
		checkObservation(t, one, want[index])
	}
	dialled := []string{
		"tcp4 " + testHost + ":5355", "udp4 " + testHost + ":137", "udp4 " + testGateway + ":53",
	}
	if attempts := fake.attempts(); !slices.Equal(attempts, dialled) {
		t.Errorf("dialled %v, want %v", attempts, dialled)
	}
}

func checkObservation(t *testing.T, got model.Observation, want wanted) {
	t.Helper()
	if got.Source != want.source || got.Reach != want.reach || got.Tier != model.TierSweep {
		t.Errorf("%s: source %q reach %q tier %q", want.source, got.Source, got.Reach, got.Tier)
	}
	if got.MAC != testMAC || got.Interface != testIface || !slices.Equal(got.Addresses, []string{testHost}) {
		t.Errorf("%s: device %q %q %v", want.source, got.MAC, got.Interface, got.Addresses)
	}
	if !got.ObservedAt.Equal(testTime) || len(got.Facts) != 1 {
		t.Fatalf("%s: at %v with facts %+v", want.source, got.ObservedAt, got.Facts)
	}
	fact := got.Facts[0]
	if fact.Field != want.field || fact.Value != want.value || fact.Level != want.level ||
		fact.Source != want.source || fact.Detail == "" || !fact.ObservedAt.Equal(testTime) {
		t.Errorf("%s: fact %+v", want.source, fact)
	}
	if want.field == model.FieldHostname {
		checkEvidence(t, got, want.value)
	}
}

func checkEvidence(t *testing.T, got model.Observation, name string) {
	t.Helper()
	if got.Evidence == nil || got.Evidence.Source != got.Source || !strings.Contains(got.Evidence.Text, name) ||
		!strings.Contains(got.Evidence.Text, testHost) {
		t.Errorf("%s: evidence %+v", got.Source, got.Evidence)
	}
}

func TestProbeStaysInScope(t *testing.T) {
	unapproved := testSubnet()
	unapproved.Approved = false
	public := model.Subnet{CIDR: "203.0.113.0/24", Gateway: "203.0.113.1", Approved: true}
	cases := []struct {
		name    string
		targets model.ProbeTargets
	}{
		{"no targets", model.ProbeTargets{}},
		{"no subnets", targetsOf(nil, host(testHost, testMAC))},
		{"not approved", targetsOf([]model.Subnet{unapproved}, host(testHost, testMAC))},
		{"not private", targetsOf([]model.Subnet{public}, host("203.0.113.5", testMAC))},
		{"not a subnet", targetsOf([]model.Subnet{{CIDR: "nonsense", Approved: true}}, host(testHost, testMAC))},
		{"outside the subnet", targetsOf([]model.Subnet{testSubnet()}, host("192.168.51.10", testMAC))},
		{"broadcast address", targetsOf([]model.Subnet{testSubnet()}, host("192.168.50.255", testMAC))},
		{"network address", targetsOf([]model.Subnet{testSubnet()}, host("192.168.50.0", testMAC))},
		{"IPv6 address", targetsOf([]model.Subnet{testSubnet()}, host("fe80::1", testMAC))},
		{"no address", targetsOf([]model.Subnet{testSubnet()}, model.ProbeHost{MAC: testMAC})},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fake := newFakeNet()
			got, err := testNames(fake, brief).Probe(context.Background(), test.targets)
			if err != nil || len(got) != 0 || len(fake.attempts()) != 0 {
				t.Errorf("got %+v, %v after dialling %v", got, err, fake.attempts())
			}
		})
	}
}

func TestProbeAsksOnlyAGatewayInsideTheSubnet(t *testing.T) {
	for name, gateway := range map[string]string{
		"none": "", "outside the subnet": "192.168.1.1", "public": "198.51.100.1",
		"broadcast": "192.168.50.255", "not an address": "router",
	} {
		t.Run(name, func(t *testing.T) {
			subnet := testSubnet()
			subnet.Gateway = gateway
			fake := namedNet(t)
			got, err := testNames(fake, patient).Probe(context.Background(),
				targetsOf([]model.Subnet{subnet}, host(testHost, "")))
			want := []string{"tcp4 " + testHost + ":5355", "udp4 " + testHost + ":137"}
			if err != nil || len(got) != 2 || !slices.Equal(fake.attempts(), want) {
				t.Errorf("got %d observations, %v after dialling %v", len(got), err, fake.attempts())
			}
		})
	}
}

func TestProbeAsksEachAddressOnce(t *testing.T) {
	fake := namedNet(t)
	got, err := testNames(fake, patient).Probe(context.Background(), targetsOf(
		[]model.Subnet{testSubnet()}, host(testHost, ""), host("::ffff:"+testHost, privateTest)))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || len(fake.attempts()) != 3 {
		t.Fatalf("got %d observations after dialling %v", len(got), fake.attempts())
	}
	if got[0].MAC != privateTest || got[0].Facts[0].Value != "true" {
		t.Errorf("privacy observation %+v", got[0])
	}
}

func TestProbeSilentAndUnreachableHosts(t *testing.T) {
	silent := newFakeNet()
	silent.udp(t, netbiosPort, func([]byte) [][]byte { return nil })
	silent.tcp(t, llmnrPort, func([]byte) []byte { return nil })
	for name, fake := range map[string]*fakeNet{"silent": silent, "unreachable": newFakeNet()} {
		t.Run(name, func(t *testing.T) {
			got, err := testNames(fake, brief).Probe(context.Background(),
				targetsOf([]model.Subnet{testSubnet()}, host(testHost, "")))
			if err != nil || len(got) != 0 {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}

func TestProbeAsksAboutAHostAtTheSameTime(t *testing.T) {
	// Each reply is held back until all three queries have arrived.
	var arrived sync.WaitGroup
	arrived.Add(3)
	meet := func() {
		arrived.Done()
		arrived.Wait()
	}
	fake := newFakeNet()
	fake.udp(t, netbiosPort, func(request []byte) [][]byte {
		meet()
		return [][]byte{nodeReply(request, nodeEntry{name: testName})}
	})
	fake.tcp(t, llmnrPort, func(request []byte) []byte {
		meet()
		return framed(ptrReply(request, llmnrName))
	})
	fake.udp(t, dnsPort, func(request []byte) [][]byte {
		meet()
		return [][]byte{ptrReply(request, dnsName)}
	})
	got, err := testNames(fake, patient).Probe(context.Background(),
		targetsOf([]model.Subnet{testSubnet()}, host(testHost, "")))
	if err != nil || len(got) != 3 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestProbeBoundsQueriesInFlight(t *testing.T) {
	const bound = 4
	fake := namedNet(t)
	names := testNames(fake, patient)
	names.atOnce = bound
	var hosts []model.ProbeHost
	for _, last := range []string{"10", "11", "12", "13", "14", "15", "16", "17"} {
		hosts = append(hosts, host("192.168.50."+last, ""))
	}
	got, err := names.Probe(context.Background(), targetsOf([]model.Subnet{testSubnet()}, hosts...))
	if err != nil || len(got) != 3*len(hosts) {
		t.Fatalf("got %d observations, %v", len(got), err)
	}
	if fake.most > bound || fake.open != 0 {
		t.Errorf("%d queries at once, %d left open", fake.most, fake.open)
	}
}

func TestProbeKeepsWhatItFoundWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake := namedNet(t)
	fake.tcp(t, llmnrPort, func([]byte) []byte {
		cancel()
		return nil
	})
	names := testNames(fake, patient)
	names.atOnce = 1
	got, err := names.Probe(ctx, targetsOf([]model.Subnet{testSubnet()}, host(testHost, "")))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v", err)
	}
	if len(got) != 1 || got[0].Source != model.SourceNetBIOS {
		t.Errorf("got %+v", got)
	}
	if attempts := fake.attempts(); len(attempts) != 2 {
		t.Errorf("dialled %v after the context ended", attempts)
	}
}

func TestProbeSendsNothingOnceCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fake := namedNet(t)
	got, err := testNames(fake, patient).Probe(ctx, targetsOf([]model.Subnet{testSubnet()}, host(testHost, "")))
	if !errors.Is(err, context.Canceled) || len(got) != 0 || len(fake.attempts()) != 0 {
		t.Errorf("got %+v, %v after dialling %v", got, err, fake.attempts())
	}
}

func TestAcquire(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	full := make(chan struct{})
	if acquire(cancelled, full) {
		t.Error("acquired after the context ended")
	}
	waiting, stop := context.WithTimeout(context.Background(), brief)
	defer stop()
	if acquire(waiting, full) {
		t.Error("acquired a slot that was never free")
	}
	if !acquire(context.Background(), make(chan struct{}, 1)) {
		t.Error("did not acquire a free slot")
	}
}
