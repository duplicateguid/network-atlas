package store

import (
	"cmp"
	"slices"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

// tagSeparator separates the tags in the value of a FieldTags fact.
const tagSeparator = ","

// compareFacts orders facts about one field, strongest first, as
// model.LevelPrecedence describes.
func compareFacts(a, b model.Fact) int {
	return cmp.Or(
		cmp.Compare(rank(model.LevelPrecedence, a.Level), rank(model.LevelPrecedence, b.Level)),
		cmp.Compare(rank(model.SourcePrecedence, a.Source), rank(model.SourcePrecedence, b.Source)),
		b.ObservedAt.Compare(a.ObservedAt),
		cmp.Compare(a.Port, b.Port),
	)
}

// rank is the position of item in order, or after all of them.
func rank[T comparable](order []T, item T) int {
	if index := slices.Index(order, item); index >= 0 {
		return index
	}
	return len(order)
}

// resolved returns the value that wins for a field. A suggestion never does.
func resolved(facts []model.Fact, field model.Field) string {
	var winner *model.Fact
	for index := range facts {
		fact := &facts[index]
		if fact.Field != field || fact.Level == model.LevelSuggested || fact.Value == "" {
			continue
		}
		if winner == nil || compareFacts(*fact, *winner) < 0 {
			winner = fact
		}
	}
	if winner == nil {
		return ""
	}
	return winner.Value
}

// resolve fills the resolved fields of a device from its facts.
func resolve(device *model.Device) {
	device.Name = resolved(device.Facts, model.FieldName)
	device.Type = model.DeviceType(resolved(device.Facts, model.FieldType))
	device.Model = resolved(device.Facts, model.FieldModel)
	device.Vendor = resolved(device.Facts, model.FieldVendor)
	device.Hostname = resolved(device.Facts, model.FieldHostname)
	device.Tags = splitTags(resolved(device.Facts, model.FieldTags))
	device.Note = resolved(device.Facts, model.FieldNote)
}

// splitTags reads a comma separated list, leaving out blank and repeated tags.
func splitTags(value string) []string {
	tags := []string{}
	for tag := range strings.SplitSeq(value, tagSeparator) {
		if tag = strings.TrimSpace(tag); tag != "" && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	return tags
}

// currentAddress returns the first address a device holds now.
func currentAddress(device model.Device) string {
	for _, address := range device.Addresses {
		if address.Current {
			return address.IP
		}
	}
	return ""
}

// describe fills a change with the device's name and vendor of now, leaving what
// was recorded where the device has none.
func describe(change *model.Change, device model.Device) {
	change.DeviceName = cmp.Or(device.Name, device.Hostname, currentAddress(device), change.DeviceName)
	change.Vendor = cmp.Or(device.Vendor, change.Vendor)
}
