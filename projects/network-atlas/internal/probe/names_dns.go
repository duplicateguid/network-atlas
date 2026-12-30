package probe

import (
	"context"
	"encoding/binary"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

const (
	typePTR = 12
	// flagRecursion asks a DNS server to look further. In an LLMNR reply the
	// same bit marks a tentative name, which is not yet the host's own.
	flagRecursion = 0x0100
	flagTentative = 0x0100
	// maxAnswers bounds the records read from one reply.
	maxAnswers = 16

	reverseZone = "in-addr"
	arpa        = "arpa"
)

// reverseLabels names the PTR record of an IPv4 address.
func reverseLabels(address netip.Addr) []string {
	bytes := address.As4()
	labels := make([]string, 0, len(bytes)+2)
	for _, value := range slices.Backward(bytes[:]) {
		labels = append(labels, strconv.Itoa(int(value)))
	}
	return append(labels, reverseZone, arpa)
}

// askDNS asks a DNS server for the name of an address.
func (n *Names) askDNS(ctx context.Context, server netip.AddrPort, address netip.Addr) string {
	id, labels := newID(), reverseLabels(address)
	request := appendQuery(id, flagRecursion, wireName(labels...), typePTR)
	return n.askUDP(ctx, server, request, func(reply []byte) (string, bool) {
		return readPTR(reply, id, labels, flagTruncated)
	})
}

// askLLMNR asks a host for its own name. RFC 4795 section 2.4 has reverse
// lookups sent to the host itself over TCP.
func (n *Names) askLLMNR(ctx context.Context, host netip.AddrPort, address netip.Addr) string {
	id, labels := newID(), reverseLabels(address)
	request := appendQuery(id, 0, wireName(labels...), typePTR)
	return n.askTCP(ctx, host, request, func(reply []byte) (string, bool) {
		return readPTR(reply, id, labels, flagTruncated|flagTentative)
	})
}

// readPTR reads the reply to a PTR query about the name in labels. A reply with
// one of the refused flags, or an error, is an answer that gives no name.
func readPTR(message []byte, id uint16, labels []string, refused uint16) (string, bool) {
	head, ok := readHeader(message)
	if !ok || !head.replies(id) || head.questions != 1 {
		return "", false
	}
	asked, offset, ok := readName(message, headerLength)
	if !ok || !slices.EqualFunc(asked, labels, strings.EqualFold) || !isPTRQuestion(message, offset) {
		return "", false
	}
	if head.flags&(refused|rcodeMask) != 0 {
		return "", true
	}
	return firstPTR(message, offset+questionTail, int(head.answers)), true
}

func isPTRQuestion(message []byte, offset int) bool {
	return offset+questionTail <= len(message) &&
		binary.BigEndian.Uint16(message[offset:]) == typePTR &&
		binary.BigEndian.Uint16(message[offset+2:]) == classIN
}

// firstPTR returns the first usable name among the answers.
func firstPTR(message []byte, offset, answers int) string {
	for range min(answers, maxAnswers) {
		answer, next, ok := readRecord(message, offset)
		if !ok {
			return ""
		}
		offset = next
		if answer.kind != typePTR || answer.class != classIN {
			continue
		}
		if name := pointedName(message, answer); name != "" {
			return name
		}
	}
	return ""
}

// pointedName reads the target of a PTR record. An address is not a name.
func pointedName(message []byte, answer record) string {
	labels, next, ok := readName(message, answer.dataAt)
	if !ok || next > answer.dataAt+len(answer.data) {
		return ""
	}
	name := cleanText(strings.Join(labels, "."), maxNameBytes)
	if _, err := netip.ParseAddr(name); err == nil {
		return ""
	}
	return name
}
