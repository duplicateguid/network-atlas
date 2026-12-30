package server

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"udit.ca/network-atlas/internal/model"
)

const (
	tagSeparator = ","
	// The most characters that a name, a type, a model or a tag, and a note may
	// have.
	maxLabel = 100
	maxNote  = 4000
	// noteControls are the control characters that a note may hold.
	noteControls = "\n\r\t"
)

// bidiControls embed, override and isolate the direction of text, which can make
// it read as something that it is not.
var bidiControls = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x202a, Hi: 0x202e, Stride: 1},
	{Lo: 0x2066, Hi: 0x2069, Stride: 1},
}}

// cleanEdit trims what the user typed, so that a blank value removes an edit as
// an empty one does, and refuses what is too long or cannot be shown.
func cleanEdit(edit model.DeviceEdit) (model.DeviceEdit, error) {
	edit.Name, edit.Type = trimmed(edit.Name), trimmed(edit.Type)
	edit.Model, edit.Note = trimmed(edit.Model), trimmed(edit.Note)
	if !fitsIfSet(edit.Name, maxLabel, "") || !fitsIfSet(edit.Type, maxLabel, "") ||
		!fitsIfSet(edit.Model, maxLabel, "") || !fitsIfSet(edit.Note, maxNote, noteControls) {
		return edit, model.ErrInvalid
	}
	if edit.Tags == nil {
		return edit, nil
	}
	tags, err := cleanTags(*edit.Tags)
	edit.Tags = &tags
	return edit, err
}

// cleanTags trims the tags and drops repeats. They are stored as one comma
// separated list, which a tag that is blank or holds a comma would not survive.
func cleanTags(typed []string) ([]string, error) {
	tags := make([]string, 0, len(typed))
	for _, tag := range typed {
		tag = strings.TrimSpace(tag)
		if tag == "" || strings.Contains(tag, tagSeparator) || !fits(tag, maxLabel, "") {
			return nil, model.ErrInvalid
		}
		if !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	if len(tags) > model.MaxTags {
		return nil, model.ErrInvalid
	}
	return tags, nil
}

// fits reports whether a text is within a length and has no control characters
// but those allowed.
func fits(text string, limit int, allowed string) bool {
	refused := func(r rune) bool {
		return !strings.ContainsRune(allowed, r) && (unicode.IsControl(r) || unicode.Is(bidiControls, r))
	}
	return utf8.RuneCountInString(text) <= limit && !strings.ContainsFunc(text, refused)
}

func fitsIfSet[T ~string](value *T, limit int, allowed string) bool {
	return value == nil || fits(string(*value), limit, allowed)
}

func trimmed[T ~string](value *T) *T {
	if value == nil {
		return nil
	}
	result := T(strings.TrimSpace(string(*value)))
	return &result
}
