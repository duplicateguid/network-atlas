package probe

import (
	"cmp"
	"crypto/rand"
	"encoding/binary"
)

// The message layout that DNS, LLMNR and NetBIOS share.
const (
	headerLength = 12
	// questionTail is the type and class after a question's name.
	questionTail = 4
	// recordHead is the type, class, lifetime and data length after a record's
	// name.
	recordHead = 10
	classIN    = 1

	flagResponse  = 0x8000
	opcodeMask    = 0x7800
	flagTruncated = 0x0200
	rcodeMask     = 0x000f

	// labelKind are the two bits that tell a label from a compression pointer.
	labelKind   = 0xc0
	offsetMask  = 0x3fff
	maxWireName = 255
	maxPointers = 8
)

type header struct {
	id, flags, questions, answers uint16
}

func readHeader(message []byte) (header, bool) {
	if len(message) < headerLength {
		return header{}, false
	}
	return header{
		id:        binary.BigEndian.Uint16(message),
		flags:     binary.BigEndian.Uint16(message[2:]),
		questions: binary.BigEndian.Uint16(message[4:]),
		answers:   binary.BigEndian.Uint16(message[6:]),
	}, true
}

// replies reports whether a header is that of the answer to a request.
func (h header) replies(id uint16) bool {
	return h.id == id && h.flags&flagResponse != 0 && h.flags&opcodeMask == 0
}

// newID returns a transaction ID that cannot be guessed.
func newID() uint16 {
	var bytes [2]byte
	_, _ = rand.Read(bytes[:]) // it never fails
	return binary.BigEndian.Uint16(bytes[:])
}

// appendQuery appends a request with one question, whose name is in wire form.
func appendQuery(id, flags uint16, name []byte, kind uint16) []byte {
	message := make([]byte, 0, headerLength+len(name)+questionTail)
	for _, value := range []uint16{id, flags, 1, 0, 0, 0} {
		message = binary.BigEndian.AppendUint16(message, value)
	}
	message = append(message, name...)
	message = binary.BigEndian.AppendUint16(message, kind)
	return binary.BigEndian.AppendUint16(message, classIN)
}

// wireName spells labels as a message carries them.
func wireName(labels ...string) []byte {
	var name []byte
	for _, label := range labels {
		name = append(name, byte(len(label)))
		name = append(name, label...)
	}
	return append(name, 0)
}

// readName reads the name at an offset and returns the offset after it.
// Pointers may only lead backwards, and their number and the length of the name
// are bounded, so a hostile message cannot make it loop.
func readName(message []byte, offset int) (labels []string, next int, ok bool) {
	// after is the end of the name where it was first left for another offset.
	length, pointers, after := 0, 0, 0
	for offset < len(message) {
		first := int(message[offset])
		switch {
		case first == 0:
			return labels, cmp.Or(after, offset+1), true
		case first&labelKind == 0:
			label, end, fits := readLabel(message, offset, length)
			if !fits {
				return nil, 0, false
			}
			labels, length, offset = append(labels, label), length+first+1, end
		case first&labelKind == labelKind:
			target, fits := readPointer(message, offset)
			if !fits || pointers == maxPointers {
				return nil, 0, false
			}
			after = cmp.Or(after, offset+2)
			pointers, offset = pointers+1, target
		default:
			return nil, 0, false
		}
	}
	return nil, 0, false
}

func readLabel(message []byte, offset, length int) (label string, end int, ok bool) {
	size := int(message[offset])
	end = offset + 1 + size
	if end > len(message) || length+size+1 > maxWireName {
		return "", 0, false
	}
	return string(message[offset+1 : end]), end, true
}

func readPointer(message []byte, offset int) (target int, ok bool) {
	if offset+2 > len(message) {
		return 0, false
	}
	target = int(binary.BigEndian.Uint16(message[offset:]) & offsetMask)
	return target, target < offset
}

type record struct {
	kind, class uint16
	// data is at offset dataAt of the message, which a name inside it needs to
	// follow pointers.
	data   []byte
	dataAt int
}

// readRecord reads the record at an offset and returns the offset after it.
func readRecord(message []byte, offset int) (record, int, bool) {
	_, offset, ok := readName(message, offset)
	if !ok || offset+recordHead > len(message) {
		return record{}, 0, false
	}
	start := offset + recordHead
	end := start + int(binary.BigEndian.Uint16(message[offset+8:]))
	if end > len(message) {
		return record{}, 0, false
	}
	return record{
		kind: binary.BigEndian.Uint16(message[offset:]), class: binary.BigEndian.Uint16(message[offset+2:]),
		data: message[start:end], dataAt: start,
	}, end, true
}
