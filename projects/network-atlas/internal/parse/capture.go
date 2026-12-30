package parse

import (
	"regexp"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	protocolTCP = "tcp"
	protocolUDP = "udp"

	unavailablePrefix = "Unavailable command:"
)

var exitStatusPattern = regexp.MustCompile(`(?m)^Exit status: (\d+)\s*$`)

// Capture says when and how a text was captured. It goes into every observation
// made from the text.
type Capture struct {
	Tier model.Tier
	At   time.Time
	// File is the name of the raw capture. A listener has none.
	File string
	// Vendor looks up who made the interface with a MAC address. SystemVendor
	// is used when it is nil.
	Vendor func(mac string) string
}

// Succeeded reports whether a raw capture is of a command that ran and exited
// with status 0. A capture that names no status counts as one that did.
func Succeeded(text string) bool {
	if strings.HasPrefix(text, unavailablePrefix) {
		return false
	}
	// The collector writes its status after the output of the command.
	matches := exitStatusPattern.FindAllStringSubmatch(text, -1)
	return len(matches) == 0 || strings.Trim(matches[len(matches)-1][1], "0") == ""
}

func (c Capture) observation(source string) model.Observation {
	return model.Observation{Source: source, Tier: c.Tier, ObservedAt: c.At}
}

// local is an observation of this machine.
func (c Capture) local(source string) model.Observation {
	result := c.observation(source)
	result.ThisMachine = true
	return result
}

// evidence keeps the lines that an observation was made from.
func (c Capture) evidence(source string, lines ...string) *model.Evidence {
	return &model.Evidence{
		Source: source, SourceFile: c.File, Tier: c.Tier, ObservedAt: c.At, Text: strings.Join(lines, "\n"),
	}
}

// stated returns a fact that a source gave as is, or none without a value.
func (c Capture) stated(field model.Field, source, value, detail string) []model.Fact {
	if value == "" {
		return nil
	}
	return []model.Fact{{
		Field: field, Value: value, Source: source, Level: model.LevelStated, ObservedAt: c.At, Detail: detail,
	}}
}

// vendorFacts names the maker of an interface, when its MAC address is listed.
func (c Capture) vendorFacts(mac string) []model.Fact {
	lookup := c.Vendor
	if lookup == nil {
		lookup = SystemVendor
	}
	vendor := lookup(mac)
	if vendor == "" {
		return nil
	}
	return []model.Fact{{
		Field: model.FieldVendor, Value: vendor, Source: model.SourceMACPrefix, Level: model.LevelDerived,
		ObservedAt: c.At, Detail: "MAC prefix lookup",
	}}
}
