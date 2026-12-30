package probe

import (
	"context"
	"encoding/binary"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

const testID = 0x1234

func testLabels() []string { return reverseLabels(netip.MustParseAddr(testHost)) }

func testQuestion(labels ...string) []byte {
	return append(wireName(labels...), words(typePTR, classIN)...)
}

func pointerTo(offset int) []byte { return words(0xc000 | uint16(offset)) }

func TestReverseLabels(t *testing.T) {
	want := []string{"10", "50", "168", "192", "in-addr", "arpa"}
	if got := testLabels(); !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestQueries(t *testing.T) {
	node := nodeStatusQuery(testID)
	wantName := "\x20CK" + strings.Repeat("A", 30) + "\x00"
	want := "\x12\x34\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00" + wantName + "\x00\x21\x00\x01"
	if string(node) != want {
		t.Errorf("node status query % x", node)
	}
	ptr := appendQuery(testID, flagRecursion, wireName(testLabels()...), typePTR)
	want = "\x12\x34\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00" +
		"\x0210\x0250\x03168\x03192\x07in-addr\x04arpa\x00\x00\x0c\x00\x01"
	if string(ptr) != want {
		t.Errorf("PTR query % x", ptr)
	}
}

func TestReadPTR(t *testing.T) {
	question := testQuestion(testLabels()...)
	owner := pointerTo(headerLength)
	target := func(labels ...string) []byte { return resource(owner, typePTR, classIN, wireName(labels...)) }
	named := target("nas", "lan")
	good := reply(testID, flagResponse, 1, 1, question, named)
	upper := testQuestion("10", "50", "168", "192", "IN-ADDR", "ARPA")
	cases := []struct {
		name    string
		message []byte
		want    string
		ours    bool
	}{
		{"answer", good, "nas.lan", true},
		{"question in another case", reply(testID, flagResponse, 1, 1, upper, named), "nas.lan", true},
		{"after another record", reply(testID, flagResponse, 1, 2, question,
			resource(owner, 5, classIN, wireName("alias")), named), "nas.lan", true},
		{"of another class", reply(testID, flagResponse, 1, 1, question,
			resource(owner, typePTR, 3, wireName("nas"))), "", true},
		{"compressed target", reply(testID, flagResponse, 1, 1, question,
			resource(owner, typePTR, classIN, append([]byte("\x03nas"), pointerTo(headerLength+22)...))),
			"nas.arpa", true},
		{"control characters", reply(testID, flagResponse, 1, 1, question, target("n\x1ba\ns\u202e")),
			"nas", true},
		{"nothing printable", reply(testID, flagResponse, 1, 1, question, target("\x01\x02")), "", true},
		{"an address for a name", reply(testID, flagResponse, 1, 1, question,
			target("192", "168", "50", "10")), "", true},
		{"no such name", reply(testID, flagResponse|3, 1, 0, question), "", true},
		{"truncated", reply(testID, flagResponse|flagTruncated, 1, 1, question, named), "", true},
		{"no answers", reply(testID, flagResponse, 1, 0, question), "", true},
		{"fewer answers than counted", reply(testID, flagResponse, 1, 3, question), "", true},
		{"data past the end", good[:len(good)-2], "", true},
		{"target past its data", reply(testID, flagResponse, 1, 1, question,
			append(slices.Clone(owner), words(typePTR, classIN, 0, 30, 1)...), []byte("\x03nas\x00")), "", true},
		{"pointer to itself", reply(testID, flagResponse, 1, 1, question,
			pointerTo(headerLength+len(question))), "", true},
		{"another ID", reply(testID+1, flagResponse, 1, 1, question, named), "", false},
		{"a query", reply(testID, 0, 1, 1, question, named), "", false},
		{"another opcode", reply(testID, flagResponse|0x2800, 1, 1, question, named), "", false},
		{"no question", reply(testID, flagResponse, 0, 1, named), "", false},
		{"another question", reply(testID, flagResponse, 1, 1, testQuestion("9", "arpa"), named), "", false},
		{"another question type", reply(testID, flagResponse, 1, 1,
			append(wireName(testLabels()...), words(1, classIN)...), named), "", false},
		{"cut short in the question", good[:headerLength+4], "", false},
		{"cut short after the name", good[:headerLength+len(question)-2], "", false},
		{"shorter than a header", good[:5], "", false},
		{"empty", nil, "", false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, ours := readPTR(test.message, testID, testLabels(), flagTruncated)
			if got != test.want || ours != test.ours {
				t.Errorf("got %q, %v; want %q, %v", got, ours, test.want, test.ours)
			}
		})
	}
}

func TestReadNodeStatus(t *testing.T) {
	const group = flagGroup
	answer := func(entries ...nodeEntry) []byte {
		return nodeReply([]byte{testID >> 8, testID & 0xff}, entries...)
	}
	record := func(kind uint16, data []byte) []byte {
		return reply(testID, flagResponse, 0, 1, resource(wireName(anyName), kind, classIN, data))
	}
	host := nodeEntry{name: testName}
	cases := []struct {
		name    string
		message []byte
		want    string
		ours    bool
	}{
		{"workstation", answer(nodeEntry{name: "WORKGROUP", flags: group},
			nodeEntry{name: "FILES", suffix: suffixServer}, host), testName, true},
		{"file server only", answer(nodeEntry{name: "FILES", suffix: suffixServer}), "FILES", true},
		{"groups only", answer(nodeEntry{name: "WORKGROUP", flags: group}), "", true},
		{"control characters", answer(nodeEntry{name: "\x01A\x1bB\xff"}), "AB", true},
		{"with a question", reply(testID, flagResponse, 1, 1,
			append(wireName(anyName), words(typeNodeStatus, classIN)...),
			resource(pointerTo(headerLength), typeNodeStatus, classIN, nodeData(host))), testName, true},
		{"cut short in the question", reply(testID, flagResponse, 1, 1, wireName(anyName)), "", true},
		{"no data", record(typeNodeStatus, nil), "", true},
		{"more names than sent", record(typeNodeStatus, []byte{9, 'A'}), "", true},
		{"another type", record(typePTR, nodeData(host)), "", true},
		{"no record", reply(testID, flagResponse, 0, 1), "", true},
		{"no answers", reply(testID, flagResponse, 0, 0), "", true},
		{"an error", reply(testID, flagResponse|2, 0, 1), "", true},
		{"another ID", reply(testID+1, flagResponse, 0, 1), "", false},
		{"a query", nodeStatusQuery(testID), "", false},
		{"empty", nil, "", false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, ours := readNodeStatus(test.message, testID)
			if got != test.want || ours != test.ours {
				t.Errorf("got %q, %v; want %q, %v", got, ours, test.want, test.ours)
			}
		})
	}
}

func TestReadNameRefusesHostileNames(t *testing.T) {
	long := strings.Repeat("a", 63)
	chain := []byte{0}
	for index := range maxPointers + 1 {
		chain = append(chain, pointerTo(max(0, 2*index-1))...)
	}
	cases := []struct {
		name    string
		message []byte
		offset  int
		ok      bool
	}{
		{"longest name", wireName(long, long, long, long[:61]), 0, true},
		{"too long", wireName(long, long, long, long), 0, false},
		{"as many pointers as allowed", chain, 2*maxPointers - 1, true},
		{"too many pointers", chain, 2*maxPointers + 1, false},
		{"pointer forwards", append(pointerTo(2), 0), 0, false},
		{"pointer loop", append([]byte("\x01a"), pointerTo(0)...), 0, false},
		{"half a pointer", []byte{0xc0}, 0, false},
		{"reserved label kind", []byte{0x40, 0}, 0, false},
		{"label past the end", []byte("\x05ab"), 0, false},
		{"no end", []byte("\x01a"), 0, false},
		{"offset past the end", []byte{0}, 4, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, _, ok := readName(test.message, test.offset); ok != test.ok {
				t.Errorf("ok = %v, want %v", ok, test.ok)
			}
		})
	}
}

// spoofed sends a reply that does not match the request before the real one.
func spoofed(request []byte, target string) [][]byte {
	wrong := ptrReply(request, "intruder")
	binary.BigEndian.PutUint16(wrong, binary.BigEndian.Uint16(request)+1)
	return [][]byte{wrong, []byte("junk"), ptrReply(request, target)}
}

func TestAskUDPWaitsForItsOwnReply(t *testing.T) {
	fake := newFakeNet()
	fake.udp(t, dnsPort, func(request []byte) [][]byte { return spoofed(request, dnsName) })
	got := testNames(fake, patient).askDNS(context.Background(),
		netip.MustParseAddrPort(testGateway+":53"), netip.MustParseAddr(testHost))
	if got != dnsName {
		t.Errorf("got %q", got)
	}
}

func TestAskUDPIgnoresAnotherSource(t *testing.T) {
	fake := newFakeNet()
	fake.udpFrom(t, dnsPort, func(request []byte) [][]byte {
		return [][]byte{ptrReply(request, dnsName)}
	}, true)
	got := testNames(fake, brief).askDNS(context.Background(),
		netip.MustParseAddrPort(testGateway+":53"), netip.MustParseAddr(testHost))
	if got != "" {
		t.Errorf("accepted %q from another port", got)
	}
}

func TestAskLLMNRRefusesBadReplies(t *testing.T) {
	tentative := func(request []byte) []byte {
		message := ptrReply(request, llmnrName)
		message[2] |= flagTentative >> 8
		return framed(message)
	}
	cases := map[string]func([]byte) []byte{
		"tentative": tentative,
		"too large": func([]byte) []byte { return words(maxStreamMessage + 1) },
		"cut short": func([]byte) []byte { return words(64) },
		"no length": func([]byte) []byte { return nil },
		"another ID": func(request []byte) []byte {
			return framed(spoofed(request, llmnrName)[0])
		},
	}
	for name, answers := range cases {
		t.Run(name, func(t *testing.T) {
			fake := newFakeNet()
			fake.tcp(t, llmnrPort, answers)
			got := testNames(fake, brief).askLLMNR(context.Background(),
				netip.MustParseAddrPort(testHost+":5355"), netip.MustParseAddr(testHost))
			if got != "" {
				t.Errorf("got %q", got)
			}
		})
	}
}
