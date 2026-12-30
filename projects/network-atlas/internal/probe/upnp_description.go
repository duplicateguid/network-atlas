package probe

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	upnpMaxDescription = 256 << 10
	upnpMaxHeader      = 16 << 10
	// upnpMaxText is the number of bytes kept of what a device says.
	upnpMaxText = 200

	upnpScheme      = "http"
	upnpDefaultPort = 80
)

// The device types that say nothing of what a device is, which many serve
// beside one that does.
var upnpGenericTypes = []string{":device:Basic:", ":device:WFADevice:"}

// The ranks of device types, the most telling first.
const (
	upnpRankSpecific = iota
	upnpRankGeneric
	upnpRankNone
)

var (
	errUPnPAddress = errors.New("not the address of the device that answered")
	errUPnPStatus  = errors.New("unexpected status")
	errUPnPSize    = errors.New("the description is too long")
	errUPnPCharset = errors.New("unsupported encoding")
)

// upnpLocation is where a device serves its description.
type upnpLocation struct {
	url  string
	host netip.AddrPort
}

// parseUPnPReply reads the answer of a device to a search.
func parseUPnPReply(datagram []byte, responder netip.Addr) (upnpLocation, bool) {
	// Some devices leave out the empty line that ends the headers.
	text := io.MultiReader(bytes.NewReader(datagram), strings.NewReader("\r\n\r\n"))
	reply, err := http.ReadResponse(bufio.NewReader(text), nil)
	if err != nil {
		return upnpLocation{}, false
	}
	_ = reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		return upnpLocation{}, false
	}
	return parseUPnPLocation(reply.Header.Get("Location"), responder)
}

// parseUPnPLocation accepts only a plain URL on the device that answered.
// Another host in the subnet is refused too, so that an answer cannot speak
// for a neighbour of its sender. The source of a datagram can be forged, so a
// device that forges it can still have this machine GET from that neighbour.
// That is inherent in SSDP, and the limits on descriptions bound it.
func parseUPnPLocation(text string, responder netip.Addr) (upnpLocation, bool) {
	location, err := url.Parse(text)
	if err != nil || location.Scheme != upnpScheme || location.User != nil {
		return upnpLocation{}, false
	}
	// A name does not parse, so that none is ever looked up.
	address, err := netip.ParseAddr(location.Hostname())
	if err != nil || address != responder {
		return upnpLocation{}, false
	}
	port := uint64(upnpDefaultPort)
	if given := location.Port(); given != "" {
		port, err = strconv.ParseUint(given, 10, 16)
	}
	if err != nil || port == 0 {
		return upnpLocation{}, false
	}
	location.Fragment = ""
	return upnpLocation{url: location.String(), host: netip.AddrPortFrom(address, uint16(port))}, true
}

// upnpDescription is the part of a description that is kept: what it says of
// the root device, not of those embedded in it.
type upnpDescription struct {
	XMLName xml.Name `xml:"root"`
	Device  struct {
		Type         string `xml:"deviceType"`
		Name         string `xml:"friendlyName"`
		Manufacturer string `xml:"manufacturer"`
		Model        string `xml:"modelName"`
	} `xml:"device"`
}

// fetch reads one description within the deadline.
func (p *UPnP) fetch(ctx context.Context, link upnpLink, location upnpLocation) (upnpDescription, error) {
	ctx, cancel := context.WithTimeout(ctx, p.fetchDeadline)
	defer cancel()
	var description upnpDescription
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location.url, nil)
	if err != nil {
		return description, err
	}
	response, err := upnpClient(link, location.host).Do(request)
	if err != nil {
		return description, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return description, fmt.Errorf("%w: %d", errUPnPStatus, response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, upnpMaxDescription+1))
	if err != nil {
		return description, err
	}
	if len(data) > upnpMaxDescription {
		return description, errUPnPSize
	}
	// The decoder knows no entities but the five of XML, and loads nothing.
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.CharsetReader = upnpCharsetReader
	err = decoder.Decode(&description)
	return description, err
}

// upnpCharsetReader reads the other encodings that devices declare. The bytes
// of Latin-1, and so of ASCII, are the first code points of Unicode. The input
// is no longer than a description may be.
func upnpCharsetReader(charset string, input io.Reader) (io.Reader, error) {
	switch strings.ToLower(charset) {
	case "iso-8859-1", "us-ascii":
	default:
		return nil, fmt.Errorf("%w: %q", errUPnPCharset, charset)
	}
	data, err := io.ReadAll(input)
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	for _, one := range data {
		_, _ = text.WriteRune(rune(one))
	}
	return strings.NewReader(text.String()), nil
}

// upnpClient returns a client that connects to one host and no other, without a
// proxy, and follows no redirect.
func upnpClient(link upnpLink, host netip.AddrPort) *http.Client {
	dialer := &net.Dialer{
		LocalAddr: net.TCPAddrFromAddrPort(netip.AddrPortFrom(link.source, 0)),
		// Control sees the address that is really connected to.
		Control: func(_, address string, _ syscall.RawConn) error {
			return checkUPnPAddress(link.scope, host, address)
		},
	}
	return &http.Client{
		Transport: &http.Transport{
			DialContext:            dialer.DialContext,
			DisableKeepAlives:      true,
			DisableCompression:     true,
			MaxResponseHeaderBytes: upnpMaxHeader,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func checkUPnPAddress(subnet scope, host netip.AddrPort, address string) error {
	dialed, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if dialed != host || !subnet.holds(dialed.Addr()) {
		return fmt.Errorf("%w: %s", errUPnPAddress, address)
	}
	return nil
}

// upnpDescribed is what one description says, made safe to keep.
type upnpDescribed struct {
	location     upnpLocation
	path         string // of the location, which does not name the port
	deviceType   string
	name         string
	manufacturer string
	model        string
}

// described returns what a description says, and false when it says nothing.
func (d upnpDescription) described(location upnpLocation) (upnpDescribed, bool) {
	said := upnpDescribed{
		location:     location,
		deviceType:   cleanUPnPText(d.Device.Type),
		name:         cleanUPnPText(d.Device.Name),
		manufacturer: cleanUPnPText(d.Device.Manufacturer),
		model:        cleanUPnPText(d.Device.Model),
	}
	if parsed, err := url.Parse(location.url); err == nil {
		said.path = parsed.RequestURI()
	}
	return said, said.deviceType+said.name+said.manufacturer+said.model != ""
}

// upnpOrder sorts by address, and then puts first the description that tells
// most of the device there. Of the descriptions that are read, which are those
// of the first upnpMaxPerAddress answers of an address, neither the order of the
// answers nor the port, which many devices change, decides what is stated.
func upnpOrder(a, b upnpDescribed) int {
	return cmp.Or(
		a.location.host.Addr().Compare(b.location.host.Addr()),
		cmp.Compare(upnpTypeRank(a.deviceType), upnpTypeRank(b.deviceType)),
		cmp.Compare(a.deviceType, b.deviceType),
		cmp.Compare(a.name, b.name),
		cmp.Compare(a.path, b.path),
		cmp.Compare(a.manufacturer, b.manufacturer),
		cmp.Compare(a.model, b.model),
		// Those left say the same, and only the evidence tells them apart.
		cmp.Compare(a.location.url, b.location.url),
	)
}

func upnpTypeRank(deviceType string) int {
	if deviceType == "" {
		return upnpRankNone
	}
	generic := func(part string) bool { return strings.Contains(deviceType, part) }
	if slices.ContainsFunc(upnpGenericTypes, generic) {
		return upnpRankGeneric
	}
	return upnpRankSpecific
}

// upnpObservations returns one observation for each address.
func upnpObservations(iface string, described []upnpDescribed, tier model.Tier, at time.Time) []model.Observation {
	slices.SortFunc(described, upnpOrder)
	var result []model.Observation
	for len(described) > 0 {
		address := described[0].location.host.Addr()
		count := 1
		for count < len(described) && described[count].location.host.Addr() == address {
			count++
		}
		result = append(result, upnpObservation(iface, described[:count], tier, at))
		described = described[count:]
	}
	return result
}

// upnpObservation states what the first description of an address says, whole:
// fields of two root devices would describe neither. The others are evidence.
func upnpObservation(iface string, described []upnpDescribed, tier model.Tier, at time.Time) model.Observation {
	device := scopedHost{address: described[0].location.host.Addr(), iface: iface}
	seen := device.observation(model.SourceUPnP, tier, at)
	seen.Reach = model.ReachAnswered
	var lines []string
	for index, said := range described {
		lines = append(lines, "location: "+cleanUPnPText(said.location.url))
		for _, stated := range []struct {
			field          model.Field
			element, value string
		}{
			{model.FieldName, "friendlyName", said.name},
			{model.FieldVendor, "manufacturer", said.manufacturer},
			{model.FieldModel, "modelName", said.model},
			{model.FieldUPnPType, "deviceType", said.deviceType},
		} {
			if stated.value == "" {
				continue
			}
			lines = append(lines, stated.element+": "+stated.value)
			if index > 0 {
				continue
			}
			// No port: identity would keep the facts of every port that a
			// device has had.
			seen.Facts = append(seen.Facts, model.Fact{
				Field: stated.field, Value: stated.value, Source: model.SourceUPnP, Level: model.LevelStated,
				ObservedAt: at, Detail: "UPnP description " + stated.element,
			})
		}
	}
	seen.Evidence = &model.Evidence{
		Source: model.SourceUPnP, Tier: tier, ObservedAt: at, Text: strings.Join(lines, "\n"),
	}
	return seen
}

// cleanUPnPText puts a text on one line, which cleanText alone would do without
// a space between the lines, and makes it safe to keep.
func cleanUPnPText(text string) string {
	return cleanText(strings.Join(strings.Fields(text), " "), upnpMaxText)
}
