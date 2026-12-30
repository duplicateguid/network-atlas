package probe

import (
	"context"
	"encoding/binary"
	"net/netip"
	"slices"
	"strings"
)

// NetBIOS node status, RFC 1002 sections 4.2.17 and 4.2.18.
const (
	typeNodeStatus = 0x0021

	// nameEntry is the size of one entry of a node status reply: a name, a
	// suffix that says what the name is for, and flags.
	nameEntry    = 18
	nameLength   = 15
	flagGroup    = 0x8000
	suffixHost   = 0x00
	suffixServer = 0x20

	encodedNameLength = 32
)

// anyName is the first level encoding of "*" padded with zero bytes to the
// sixteen of a NetBIOS name: each half of each byte becomes a letter.
var anyName = "CK" + strings.Repeat("A", encodedNameLength-2)

func nodeStatusQuery(id uint16) []byte {
	return appendQuery(id, 0, wireName(anyName), typeNodeStatus)
}

// askNetBIOS asks a host for its names.
func (n *Names) askNetBIOS(ctx context.Context, host netip.AddrPort) string {
	id := newID()
	return n.askUDP(ctx, host, nodeStatusQuery(id), func(reply []byte) (string, bool) {
		return readNodeStatus(reply, id)
	})
}

// readNodeStatus reads the name of the host from a node status reply.
func readNodeStatus(message []byte, id uint16) (string, bool) {
	head, ok := readHeader(message)
	if !ok || !head.replies(id) {
		return "", false
	}
	if head.flags&rcodeMask != 0 || head.answers == 0 {
		return "", true
	}
	offset, ok := skipQuestions(message, int(head.questions))
	if !ok {
		return "", true
	}
	answer, _, ok := readRecord(message, offset)
	if !ok || answer.kind != typeNodeStatus || answer.class != classIN {
		return "", true
	}
	return hostName(answer.data), true
}

// skipQuestions returns the offset after the questions, which a node status
// reply usually leaves out.
func skipQuestions(message []byte, questions int) (int, bool) {
	offset := headerLength
	for range questions {
		_, next, ok := readName(message, offset)
		if !ok || next+questionTail > len(message) {
			return 0, false
		}
		offset = next + questionTail
	}
	return offset, true
}

// hostName picks the name of the workstation service, or failing that of the
// file server, from the data of a reply. A group name is a workgroup, not the
// host.
func hostName(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	count, entries := int(data[0]), data[1:]
	if len(entries) < count*nameEntry {
		return ""
	}
	names := map[byte]string{}
	for entry := range slices.Chunk(entries[:count*nameEntry], nameEntry) {
		suffix, flags := entry[nameLength], binary.BigEndian.Uint16(entry[nameLength+1:])
		name := cleanText(strings.TrimRight(string(entry[:nameLength]), " \x00"), nameLength)
		if flags&flagGroup == 0 && names[suffix] == "" {
			names[suffix] = name
		}
	}
	if names[suffixHost] != "" {
		return names[suffixHost]
	}
	return names[suffixServer]
}
