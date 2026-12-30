// Package parse turns the output of the system tools that discovery runs into
// model observations. It works on text and sends nothing.
//
// Run reads a finished run directory as a whole. The other functions take the
// text of one capture, or one line of a tool that keeps running:
// NeighbourLine reads `ip neigh show` and `ip monitor neigh`, and MDNSLine reads
// `avahi-browse -arpk`. Both share the rules of the capture parsers, so a listener
// and a sweep describe a device in the same way.
//
// Nothing here says what a device is. Type, title and service labels are the
// Classifier's; the kind of a Peripheral is set here, since a Classifier does
// not see it.
//
// Sockets, USB, PCI and Bluetooth return an observation even when the text lists
// nothing, which clears what was known from that source. Call them, and
// Interfaces, only for a capture that Succeeded.
package parse
