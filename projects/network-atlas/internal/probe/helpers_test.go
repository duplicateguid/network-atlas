package probe

import (
	"net/netip"
	"testing"

	"udit.ca/network-atlas/internal/model"
)

func TestCleanText(t *testing.T) {
	cases := []struct {
		name, value string
		maxBytes    int
		want        string
	}{
		{"plain", "nas.lan", 20, "nas.lan"},
		{"trimmed", "  nas \t", 20, "nas"},
		{"control and format characters", "a\x00b\x1b[31mc\u202ed", 20, "ab[31mcd"},
		{"invalid UTF-8", "a\xffb", 20, "ab"},
		{"cut", "abcdef", 4, "abcd"},
		{"cut between runes", "abé", 3, "ab"},
		{"cut at a space", "ab cd", 3, "ab"},
		{"nothing left", "\n", 20, ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := cleanText(test.value, test.maxBytes); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestPrivateMAC(t *testing.T) {
	cases := []struct {
		name, mac   string
		private, ok bool
	}{
		{"assigned by the maker", testMAC, false, true},
		{"locally administered", privateTest, true, true},
		{"upper case with dashes", "DA-00-5E-00-53-01", true, true},
		{"multicast", "01:00:5e:00:00:01", false, false},
		{"broadcast", "ff:ff:ff:ff:ff:ff", false, false},
		{"zero", "00:00:00:00:00:00", false, false},
		{"eight bytes", "02:00:5e:10:00:00:00:01", false, false},
		{"empty", "", false, false},
		{"nonsense", "router", false, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			private, ok := privateMAC(test.mac)
			if private != test.private || ok != test.ok {
				t.Errorf("got %v, %v; want %v, %v", private, ok, test.private, test.ok)
			}
		})
	}
}

func TestScopeOf(t *testing.T) {
	wide := model.Subnet{CIDR: "192.168.0.0/16", Interface: "wlan0", Approved: true}
	single := model.Subnet{CIDR: "10.0.0.7/32", Interface: "wg0", Approved: true}
	scopes := approvedScopes([]model.Subnet{wide, testSubnet(), single})
	cases := []struct {
		name, address, iface, want string
		found                      bool
	}{
		{"on its interface", testHost, testIface, testIface, true},
		{"on the other interface", testHost, "wlan0", "wlan0", true},
		{"unknown interface", testHost, "", "wlan0", true},
		{"only in the wide one", "192.168.7.7", testIface, "wlan0", true},
		{"a single address", "10.0.0.7", "", "wg0", true},
		{"reserved in the narrow one", "192.168.50.255", "wlan0", "", false},
		{"in none", "10.0.0.8", "", "", false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, found := scopeOf(scopes, netip.MustParseAddr(test.address), test.iface)
			if found != test.found || got.iface != test.want {
				t.Errorf("got %q, %v; want %q, %v", got.iface, found, test.want, test.found)
			}
		})
	}
}

func TestScopedHostsKeepTheNamedInterface(t *testing.T) {
	named := host(testHost, testMAC)
	named.Interface = "br0"
	got := scopedHosts(targetsOf([]model.Subnet{testSubnet()}, named, host("192.168.50.11", "")))
	if len(got) != 2 || got[0].iface != "br0" || got[1].iface != testIface {
		t.Errorf("got %+v", got)
	}
}
