package parse

import (
	"testing"

	"udit.ca/network-atlas/internal/model"
)

func TestHostAndGateways(t *testing.T) {
	const about = "Collected: 2026-01-01T00:00:00+00:00\nHostname: test-host\nKernel: Linux test x86_64\nno pair\n"
	routes := "default via 192.168.1.1 dev enp1s0 src 192.168.1.2\ndefault dev tun0 scope link\n192.168.1.0/24 dev enp1s0\n"
	equal(t, "host", Host(about, routes), model.Host{Hostname: "test-host", Kernel: "Linux test x86_64", Interface: "enp1s0"})
	equal(t, "empty host", Host("", ""), model.Host{})

	gateway := one(t, Gateways(routes, testCapture()))
	equal(t, "gateway", gateway.Gateway, true)
	equal(t, "reach", gateway.Reach, model.Reach(""))
	equal(t, "addresses", gateway.Addresses, []string{routerIP})

	named := one(t, Hostname(model.Host{Hostname: "test-host"}, testCapture()))
	if !named.ThisMachine || named.Evidence != nil || factValue(named, model.FieldHostname) != "test-host" {
		t.Errorf("hostname %+v", named)
	}
	equal(t, "no hostname", Hostname(model.Host{}, testCapture()), []model.Observation(nil))
}

func TestInterfaces(t *testing.T) {
	text := "Command: ip\n    inet 10.0.0.9/8 stray\n" +
		"1: lo: <LOOPBACK>\n    link/loopback 00:00:00:00:00:00\n    inet 127.0.0.1/8 scope host lo\n" +
		"2: enp1s0: <UP>\n    link/ether ac:39:3d:c6:ad:d4 brd ff:ff:ff:ff:ff:ff\n    inet 192.168.1.2/24 scope global enp1s0\n    inet6 fe80::2/64 scope link\n" +
		"3: veth1@if2: <UP>\n    link/ether ac:39:3d:c6:ad:d4 brd ff:ff:ff:ff:ff:ff\n"
	got := Interfaces(text, "enp1s0", testCapture())
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	checkFacts(t, got)
	for index, name := range []string{"lo", "enp1s0", "veth1"} {
		equal(t, "interface", got[index].Interface, name)
		equal(t, "this machine", got[index].ThisMachine, true)
		equal(t, "source", got[index].Source, model.SourceIP)
	}
	equal(t, "addresses", got[1].Addresses, []string{"192.168.1.2", "fe80::2"})
	equal(t, "mac", got[1].MAC, testMAC)
	equal(t, "vendor", factValue(got[1], model.FieldVendor), testVendor)
	equal(t, "vendor of a secondary interface", factValue(got[2], model.FieldVendor), "")
}

func TestNameServers(t *testing.T) {
	seen := one(t, NameServers("IP4.DNS[1]:      9.9.9.9\nIP4.DNS[2]:  1.1.1.1\nIP4.DNS[1]: 9.9.9.9\n", testCapture()))
	equal(t, "servers", factValue(seen, model.FieldDNS), "1.1.1.1 · 9.9.9.9")
	equal(t, "none", NameServers("", testCapture()), []model.Observation(nil))
}

func TestSockets(t *testing.T) {
	text := "Netid State Recv-Q Send-Q Local Address:Port Peer\n" +
		"tcp LISTEN 0 10 0.0.0.0:22 0.0.0.0:* users:((\"sshd\",pid=1,fd=1))\n" +
		"tcp LISTEN 0 10 [::1]:631 [::]:*\n" +
		"udp UNCONN 0 0 127.0.0.53%lo:53 0.0.0.0:*\n" +
		"tcp LISTEN 0 10 [::ffff:127.0.0.1]:8080 *:*\n" +
		"tcp LISTEN 0 10 *:40000 *:*\n" +
		"udp UNCONN 0 0 0.0.0.0:40001 0.0.0.0:*\n" +
		"tcp LISTEN 0 10 nowhere *:*\ntcp LISTEN 0 10 *:http *:*\ntcp short\n"
	seen := one(t, Sockets(text, testCapture()))
	service := func(name, protocol string, port int, bind, process string, exposure model.Exposure) model.Service {
		return model.Service{Name: name, Protocol: protocol, Port: port, Source: model.SourceSockets, Exposure: exposure, Binds: []string{bind}, Process: process}
	}
	equal(t, "services", seen.Services, []model.Service{
		service("sshd", "tcp", 22, "0.0.0.0", "sshd", model.ExposureNetwork),
		service("tcp/631", "tcp", 631, "::1", "", model.ExposureLoopback),
		service("udp/53", "udp", 53, "127.0.0.53%lo", "", model.ExposureLoopback),
		service("tcp/8080", "tcp", 8080, "::ffff:127.0.0.1", "", model.ExposureLoopback),
		service("tcp/40000", "tcp", 40000, "*", "", model.ExposureNetwork),
	})
	if empty := one(t, Sockets("", testCapture())); !empty.ThisMachine || len(empty.Services) != 0 {
		t.Errorf("empty list %+v", empty)
	}
}

func TestUSB(t *testing.T) {
	text := "Bus 001 Device 001: ID 1d6b:0002 Linux Foundation 2.0 root hub\n" +
		"Bus 001 Device 002: ID 046d:08e5 Logitech, Inc. C920 PRO HD Webcam\n" +
		"Bus 001 Device 003: ID 3434:0001 Keychron K2\nBus 001 Device 004: ID 1038:0001 SteelSeries Arctis 7\n" +
		"Bus 001 Device 005: ID 0951:0001 Flash Drive\n"
	seen := one(t, USB(text, testCapture()))
	kinds := []string{}
	for _, part := range seen.Peripherals {
		kinds = append(kinds, part.Kind)
	}
	equal(t, "kinds", kinds, []string{"camera", "keyboard", "audio", "usb"})
	equal(t, "camera", seen.Peripherals[0], model.Peripheral{
		ID: "usb-001-002", Category: model.PeripheralUSB, Kind: "camera", Name: "Logitech, Inc. C920 PRO HD Webcam",
		Subtitle: "USB device · 046d:08e5", Location: "Bus 001 · device 002", Facts: map[string]string{"USB ID": "046d:08e5"},
		Source: model.SourceUSB, SourceFile: "capture.txt",
	})
}

func TestPCI(t *testing.T) {
	text := "00:00.0 Host bridge [0600]: Example [1022:1480]\n" +
		"04:00.0 Ethernet controller [0200]: Realtek RTL8111 [10ec:8168]\n05:00.1 Audio device [0403]: Example HDA [1:2]\n"
	seen := one(t, PCI(text, testCapture()))
	if len(seen.Peripherals) != 2 || seen.Peripherals[1].Kind != "audio" {
		t.Fatalf("got %+v", seen.Peripherals)
	}
	equal(t, "network card", seen.Peripherals[0], model.Peripheral{
		ID: "pci-04-00-0", Category: model.PeripheralInternal, Kind: "chip", Name: "Realtek RTL8111 [10ec:8168]",
		Subtitle: "Ethernet controller [0200]", Location: "PCI 04:00.0",
		Facts:  map[string]string{"Function": "04:00.0", "Class": "Ethernet controller [0200]"},
		Source: model.SourcePCI, SourceFile: "capture.txt",
	})
}

func TestBluetooth(t *testing.T) {
	controller := "Controller 00:00:5E:00:53:01 (public)\n\tName: test-host\n\tAlias: other\nController 00:00:5E:00:53:09\n\tName: second\n"
	paired := "Device 00:00:5E:00:53:02 Headphones\nDevice 00:00:5E:00:53:03 \n"
	seen := one(t, Bluetooth(controller, paired, "Device 00:00:5E:00:53:02 Headphones\n", testCapture()))
	got := [][]string{}
	for _, part := range seen.Peripherals {
		got = append(got, []string{part.ID, part.Kind, part.Name, part.Facts["Address"], part.Facts["Connected"]})
	}
	equal(t, "parts", got, [][]string{
		{"bt-controller", "controller", "test-host", "00:00:5e:00:53:01", ""},
		{"bt-00-00-5e-00-53-02", "device", "Headphones", "00:00:5e:00:53:02", "yes"},
		{"bt-00-00-5e-00-53-03", "device", "00:00:5e:00:53:03", "00:00:5e:00:53:03", "no"},
	})
	equal(t, "nothing", len(one(t, Bluetooth("No default controller available\n", "", "", testCapture())).Peripherals), 0)
}

func TestSucceeded(t *testing.T) {
	for text, want := range map[string]bool{
		"":                         true,
		"output\nExit status: 0\n": true,
		"Exit status: 0\n\nExit status: 124\nFinished: now\n": false,
		"Unavailable command: lsusb\n":                        false,
	} {
		equal(t, text, Succeeded(text), want)
	}
}
