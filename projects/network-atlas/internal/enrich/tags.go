package enrich

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"udit.ca/network-atlas/internal/model"
)

const (
	// maxTags is how many tags an answer may suggest for a device.
	maxTags     = 2
	maxTagRunes = 30
	// tagSeparator separates the tags in the value of a FieldTags fact.
	tagSeparator = ","
)

// spellings are the user's own tags by tagKey. They stay on this machine: an
// answer is matched to them, and no request holds them.
type spellings map[string]string

// tagKey is the same for tags that differ only in case, spaces, hyphens and
// underscores.
func tagKey(tag string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || unicode.IsSpace(r) || unicode.Is(unicode.Pd, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, tag)
}

// usableTags trims the tags of an answer and keeps the first ones that can be
// suggested. The others are dropped, as they do not make the answer wrong.
func usableTags(proposed []string) []string {
	var tags []string
	seen := map[string]bool{}
	for _, tag := range proposed {
		tag = strings.TrimSpace(tag)
		key := tagKey(tag)
		if key == "" || seen[key] || !acceptableTag(tag) {
			continue
		}
		seen[key] = true
		tags = append(tags, tag)
	}
	return tags[:min(len(tags), maxTags)]
}

func acceptableTag(tag string) bool {
	return utf8.ValidString(tag) && utf8.RuneCountInString(tag) <= maxTagRunes &&
		!strings.Contains(tag, tagSeparator) && !strings.ContainsFunc(tag, isUnseen)
}

// ownSpellings collects the tags that the user gave any of the devices. Of two
// spellings of one tag it keeps the first.
func ownSpellings(devices []model.Device) spellings {
	own := spellings{}
	for _, device := range devices {
		for _, fact := range device.Facts {
			if fact.Field != model.FieldTags || fact.Level != model.LevelYours {
				continue
			}
			for tag := range strings.SplitSeq(fact.Value, tagSeparator) {
				tag = strings.TrimSpace(tag)
				if key := tagKey(tag); key != "" && own[key] == "" {
					own[key] = tag
				}
			}
		}
	}
	return own
}

// readSpellings returns nil, with which no tags are suggested, when the tags
// cannot be read: another spelling of a tag would end up beside the user's own.
func (q *Queue) readSpellings(ctx context.Context) spellings {
	devices, err := q.store.Devices(ctx)
	if err != nil {
		q.logf("reading the tags: %v", err)
		return nil
	}
	return ownSpellings(devices)
}

// newTags returns the tags of an answer that tell something new about a device,
// as the user spells them. Accepting them never passes model.MaxTags.
func newTags(device model.Device, answer model.EnrichAnswer, own spellings) []string {
	if own == nil || len(device.Tags) >= model.MaxTags-maxTags {
		return nil
	}
	known := append([]string{
		string(device.Type), device.Vendor, device.Model, device.Name,
		string(answer.Type), answer.Model, answer.Name,
	}, device.Tags...)
	var tags []string
	for _, tag := range answer.Tags {
		key := tagKey(tag)
		if slices.ContainsFunc(known, func(text string) bool { return tagKey(text) == key }) {
			continue
		}
		if spelling := own[key]; spelling != "" {
			tag = spelling
		}
		tags = append(tags, tag)
	}
	return tags
}
