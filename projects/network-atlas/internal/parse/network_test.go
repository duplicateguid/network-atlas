package parse

import (
	"strings"
	"testing"

	"udit.ca/network-atlas/internal/model"
)

func TestNeighbourLine(t *testing.T) {
	for name, test := range map[string]struct {
		line, address, mac, iface, state, vendor string
		reach                                    model.Reach
	}{
		"reachable": {"192.168.1.1 dev enp1s0 lladdr AC:39:3D:C6:AD:D4 REACHABLE", routerIP, testMAC, "enp1s0", "REACHABLE", testVendor, model.ReachAnswered},
		"stale":     {"192.168.1.1 dev enp1s0 lladdr aa:bb:cc:dd:ee:ff STALE", routerIP, "aa:bb:cc:dd:ee:ff", "enp1s0", "STALE", "", model.ReachCached},
		"router and protocol": {"fe80::1 dev wlan0 lladdr aa:bb:cc:dd:ee:ff router REACHABLE proto zebra ", "fe80::1", "aa:bb:cc:dd:ee:ff", "wlan0",
			"REACHABLE", "", model.ReachAnswered},
		"failed":        {"192.168.1.9 dev enp1s0 FAILED", "192.168.1.9", "", "enp1s0", "FAILED", "", model.ReachLost},
		"incomplete":    {"192.168.1.9 dev enp1s0 INCOMPLETE", "192.168.1.9", "", "enp1s0", "INCOMPLETE", "", model.ReachCached},
		"deleted":       {"Deleted 192.168.1.9 dev enp1s0 lladdr aa:bb:cc:dd:ee:ff REACHABLE", "192.168.1.9", "aa:bb:cc:dd:ee:ff", "enp1s0", "DELETED", "", model.ReachLost},
		"without words": {"192.168.1.9 lladdr", "192.168.1.9", "", "", "", "", model.ReachCached},
	} {
		t.Run(name, func(t *testing.T) {
			seen, ok := NeighbourLine(test.line, testCapture())
			if !ok {
				t.Fatal("line was not read")
			}
			checkFacts(t, []model.Observation{seen})
			equal(t, "addresses", seen.Addresses, []string{test.address})
			equal(t, "mac", seen.MAC, test.mac)
			equal(t, "interface", seen.Interface, test.iface)
			equal(t, "reach", seen.Reach, test.reach)
			equal(t, "state", factValue(seen, model.FieldNeighbour), test.state)
			equal(t, "vendor", factValue(seen, model.FieldVendor), test.vendor)
			equal(t, "evidence", seen.Evidence.Text, strings.TrimSpace(test.line))
		})
	}
	for _, line := range []string{"", "Deleted ", "Command: ip neigh show", "Exit status: 0", "Unavailable command: ip"} {
		if _, ok := NeighbourLine(line, testCapture()); ok {
			t.Errorf("%q was read as a neighbour", line)
		}
	}
}

func TestNeighbours(t *testing.T) {
	got := Neighbours("Command: ip neigh show\n\n192.168.1.1 dev a lladdr ac:39:3d:c6:ad:d4 REACHABLE\nfe80::1 dev a FAILED\n\nExit status: 0\n", testCapture())
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestNmap(t *testing.T) {
	seen := one(t, Nmap("Nmap scan report for router.local (192.168.1.1)\nHost is up (0.0020s latency).\n", testCapture()))
	checkFacts(t, []model.Observation{seen})
	equal(t, "addresses", seen.Addresses, []string{routerIP})
	equal(t, "reach", seen.Reach, model.ReachAnswered)
	equal(t, "hostname", factValue(seen, model.FieldHostname), "router.local")
	equal(t, "latency", factValue(seen, model.FieldLatency), "2 ms")
	if !strings.Contains(seen.Evidence.Text, "latency") {
		t.Errorf("evidence %q", seen.Evidence.Text)
	}

	several := Nmap("Host is up (0.1s latency).\n"+
		"Nmap scan report for 192.168.1.2\nHost is up.\n"+
		"Nmap scan report for 192.168.1.3 [host down]\nHost is up (0.5s latency).\n"+
		"Nmap scan report for 999.1.1.1\n"+
		"Nmap scan report for nowhere\n"+
		"Nmap scan report for 192.168.1.4\nHost is up (1.2.3s latency).\n"+
		"Nmap done: 256 IP addresses (2 hosts up)\n", testCapture())
	if len(several) != 2 || several[0].Addresses[0] != "192.168.1.2" || several[1].Addresses[0] != displayIP {
		t.Fatalf("got %+v", several)
	}
	for _, host := range several {
		if len(host.Facts) != 0 {
			t.Errorf("unexpected facts %+v", host.Facts)
		}
	}
}

const castRecord = "= eth0 IPv4 Office display _googlecast._tcp local\n hostname = [hub.local]\n address = [192.168.1.4]\n" +
	" port = [8009]\n txt = [\"fn=Office display\" \"md=Google Nest Hub\"]\n"

func TestMDNS(t *testing.T) {
	seen := one(t, MDNS(castRecord, testCapture()))
	checkFacts(t, []model.Observation{seen})
	equal(t, "addresses", seen.Addresses, []string{displayIP})
	equal(t, "interface", seen.Interface, "eth0")
	equal(t, "reach", seen.Reach, model.ReachAdvertised)
	equal(t, "services", seen.Services, []model.Service{{
		Name: "_googlecast._tcp", Instance: "Office display", Protocol: "tcp", Port: 8009,
		Source: model.SourceMDNS, Exposure: model.ExposureUnknown,
	}})
	equal(t, "hostname", factValue(seen, model.FieldHostname), "hub.local")
	equal(t, "name", factValue(seen, model.FieldName), "Office display")
	equal(t, "model", factValue(seen, model.FieldModel), "Google Nest Hub")
	for _, fact := range seen.Facts {
		equal(t, "port of "+string(fact.Field), fact.Port, 8009)
	}
}

func TestMDNSRecords(t *testing.T) {
	text := " address = [192.168.1.200]\n" +
		"+   eth0 IPv4 Pending                                       Web Site             local\n" +
		"=   eth0 IPv4 Admin page                                    Web Site             local\n" +
		"   hostname = [box.local]\n   address = [192.168.1.5]\n   port = [80]\n   txt = []\n" +
		"=   eth0 IPv4 Files                                         Microsoft Windows Network local\n" +
		"   address = [192.168.1.5]\n   port = [445]\n   txt = [\"   address = [10.0.0.1]\"]\n" +
		"=   eth0 IPv6 Mesh _meshcop._udp local\n   address = [fe80::5]\n   port = [49154]\n   txt = [\"mn=BorderRouter\"]\n" +
		"=   eth0 IPv4 Odd Unheard Of local\n   address = [192.168.1.6]\n   port = [0]\n" +
		"=   eth0 IPv4 Unresolved _http._tcp local\n" +
		"\nExit status: 124\n"
	got := MDNS(text, testCapture())
	if len(got) != 4 {
		t.Fatalf("got %d observations: %+v", len(got), got)
	}
	services := []model.Service{}
	for _, seen := range got {
		services = append(services, seen.Services...)
	}
	service := func(name, instance, protocol string, port int) model.Service {
		return model.Service{Name: name, Instance: instance, Protocol: protocol, Port: port, Source: model.SourceMDNS, Exposure: model.ExposureUnknown}
	}
	equal(t, "services", services, []model.Service{
		service("_http._tcp", "Admin page", "tcp", 80),
		service("_smb._tcp", "Files", "tcp", 445),
		service("_meshcop._udp", "Mesh", "udp", 49154),
	})
	equal(t, "spoofed address", got[1].Addresses, []string{"192.168.1.5"})
	equal(t, "model", factValue(got[2], model.FieldModel), "BorderRouter")
}

func TestMDNSLine(t *testing.T) {
	line := `=;eth0;IPv4;Living\032Room\032\(caf\195\169\)\.;_googlecast._tcp;local;hub.local;192.168.1.4;8009;"id=1;2" "fn=Living \"Room\"" "md=Hub\009"` + "\n"
	seen, ok := MDNSLine(line, testCapture())
	if !ok {
		t.Fatal("line was not read")
	}
	equal(t, "instance", seen.Services[0].Instance, "Living Room (café).")
	equal(t, "name", factValue(seen, model.FieldName), `Living "Room"`)
	equal(t, "model", factValue(seen, model.FieldModel), "Hub")
	equal(t, "evidence", seen.Evidence.Text, strings.TrimSpace(line))

	for _, ignored := range []string{
		"", "+;eth0;IPv4;Hub;_http._tcp;local", "-;eth0;IPv4;Hub;_http._tcp;local",
		`=;eth0;IPv4;Hub;_http._tcp;example.com;hub.example.com;192.168.1.4;80;`,
		`=;eth0;IPv4;Hub;_http._tcp;local;hub.local;nowhere;80;`,
	} {
		if _, ok := MDNSLine(ignored, testCapture()); ok {
			t.Errorf("%q was read as a service", ignored)
		}
	}
}

// A sweep and a listener must agree, or a service would be listed twice.
func TestMDNSLineMatchesCapture(t *testing.T) {
	want := one(t, MDNS(castRecord, testCapture()))
	got, ok := MDNSLine(`=;eth0;IPv4;Office\032display;_googlecast._tcp;local;hub.local;192.168.1.4;8009;"fn=Office display" "md=Google Nest Hub"`, testCapture())
	if !ok {
		t.Fatal("line was not read")
	}
	got.Evidence, want.Evidence = nil, nil
	equal(t, "observation", got, want)
	named, _ := MDNSLine(`=;eth0;IPv4;Admin;Web Site;local;box.local;192.168.1.5;80;`, testCapture())
	equal(t, "displayed type", named.Services[0].Name, "_http._tcp")
}

func TestResolvedNames(t *testing.T) {
	seen := one(t, ResolvedNames("Address: 192.168.1.4\n192.168.1.4\thub.local\nExit status: 0\n\nAddress: 192.168.1.5\nTimed out after 2 seconds\n", testCapture()))
	equal(t, "reach", seen.Reach, model.Reach(""))
	equal(t, "addresses", seen.Addresses, []string{displayIP})
	equal(t, "hostname", factValue(seen, model.FieldHostname), "hub.local")
	equal(t, "port", seen.Facts[0].Port, 0)
}

func TestVendors(t *testing.T) {
	vendors := parseVendors("# comment\nAC393D eero\nAC393D other\nAC393D1 longer block\nBAD\n")
	for mac, want := range map[string]string{testMAC: "eero", "02:00:00:00:00:01": "", "": ""} {
		equal(t, mac, vendorOf(vendors, mac), want)
	}
	equal(t, "without a MAC", SystemVendor(""), "")
	equal(t, "default lookup", (Capture{}).vendorFacts(""), []model.Fact(nil))
}
