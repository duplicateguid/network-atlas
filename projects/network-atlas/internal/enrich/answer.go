package enrich

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"udit.ca/network-atlas/internal/model"
)

const (
	// MaxAnswerBytes is the longest model output DecodeAnswers reads.
	MaxAnswerBytes = 64 << 10

	maxNameRunes      = 80
	maxRationaleRunes = 500

	// The fields of one entry of an answer, as model.EnrichAnswer names them.
	typeKey       = "type"
	modelKey      = "model"
	nameKey       = "name"
	tagsKey       = "tags"
	confidenceKey = "confidence"
	rationaleKey  = "rationale"

	stringType = "string"
)

// deviceTypes and confidences are the values an answer may use.
var (
	deviceTypes = []model.DeviceType{
		model.TypeUnknown, model.TypeRouter, model.TypeComputer, model.TypeDisplay, model.TypeSpeaker,
		model.TypeTV, model.TypePrinter, model.TypeNAS, model.TypePhone, model.TypePeripheral,
	}
	confidences = []model.Confidence{model.ConfidenceLow, model.ConfidenceMedium, model.ConfidenceHigh}
)

// schema is the part of JSON Schema that AnswerSchema needs.
type schema struct {
	Type                 string            `json:"type,omitempty"`
	Description          string            `json:"description,omitempty"`
	Enum                 []string          `json:"enum,omitempty"`
	MaxLength            int               `json:"maxLength,omitempty"`
	Items                *schema           `json:"items,omitempty"`
	MaxItems             int               `json:"maxItems,omitempty"`
	Properties           map[string]schema `json:"properties,omitempty"`
	Required             []string          `json:"required,omitempty"`
	AdditionalProperties *bool             `json:"additionalProperties,omitempty"`
}

// objectSchema describes an object that has all of the properties and no other.
func objectSchema(properties map[string]schema) schema {
	closed := false
	required := slices.Sorted(maps.Keys(properties))
	return schema{Type: "object", Properties: properties, Required: required, AdditionalProperties: &closed}
}

func textSchema(description string, limit int) schema {
	return schema{
		Type:        stringType,
		Description: fmt.Sprintf("%s At most %d characters.", description, limit),
		MaxLength:   limit,
	}
}

func listSchema(description string, items schema, limit int) schema {
	return schema{
		Type:        "array",
		Description: fmt.Sprintf("%s At most %d.", description, limit),
		Items:       &items,
		MaxItems:    limit,
	}
}

func enumSchema[T ~string](description string, values []T) schema {
	result := schema{Type: stringType, Description: description}
	for _, value := range values {
		result.Enum = append(result.Enum, string(value))
	}
	return result
}

// AnswerSchema returns the JSON Schema of the answer to a request: an object
// whose "answers" has one entry for each device, under its key.
func AnswerSchema(request model.EnrichRequest) (json.RawMessage, error) {
	entry := objectSchema(map[string]schema{
		typeKey:  enumSchema("What the device is, or unknown.", deviceTypes),
		modelKey: textSchema("The likely product, or empty when the evidence does not show it.", maxNameRunes),
		nameKey:  textSchema("A short name to suggest to the owner, or empty.", maxNameRunes),
		tagsKey: listSchema(
			"What the device is used for or where it belongs, or empty when the evidence shows neither. Never the type, vendor or model.",
			textSchema("A short label.", maxTagRunes), maxTags),
		confidenceKey: enumSchema("How sure the answer is.", confidences),
		rationaleKey:  textSchema("One sentence naming the evidence behind the answer.", maxRationaleRunes),
	})
	entries := map[string]schema{}
	for _, device := range request.Devices {
		entries[device.Key] = entry
	}
	const answers = "answers"
	return json.Marshal(objectSchema(map[string]schema{answers: objectSchema(entries)}))
}

// DecodeAnswers reads model output that should follow AnswerSchema(request). It
// returns the valid entries and leaves out those that are invalid or answer a
// key that was not asked about. An output that is too long, is not such a JSON
// object or has no valid entry is an error that wraps model.ErrInvalid.
func DecodeAnswers(output []byte, request model.EnrichRequest) (map[string]model.EnrichAnswer, error) {
	if len(output) > MaxAnswerBytes {
		return nil, fmt.Errorf("%w: the answer is longer than %d bytes", model.ErrInvalid, MaxAnswerBytes)
	}
	var envelope struct {
		Answers map[string]json.RawMessage `json:"answers"`
	}
	if err := decodeStrict(output, &envelope); err != nil {
		return nil, fmt.Errorf("%w: the answer is not the JSON asked for: %w", model.ErrInvalid, err)
	}
	valid := map[string]model.EnrichAnswer{}
	for _, device := range request.Devices {
		var answer model.EnrichAnswer
		if decodeStrict(envelope.Answers[device.Key], &answer) != nil {
			continue
		}
		if answer, err := checkAnswer(answer); err == nil {
			valid[device.Key] = answer
		}
	}
	if len(valid) == 0 {
		return nil, fmt.Errorf("%w: the answer has no valid entry", model.ErrInvalid)
	}
	return valid, nil
}

// decodeStrict decodes exactly one JSON value without unknown fields.
func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("%w: more follows the value", model.ErrInvalid)
	}
	return nil
}

// checkAnswer returns the answer with surrounding space removed, or an error
// that wraps model.ErrInvalid. An answer that identifies nothing is valid: the
// model has seen the device and cannot tell. Unusable tags are left out.
func checkAnswer(answer model.EnrichAnswer) (model.EnrichAnswer, error) {
	if answer.Type != "" && !slices.Contains(deviceTypes, answer.Type) {
		return model.EnrichAnswer{}, fmt.Errorf("%w: unknown device type", model.ErrInvalid)
	}
	if !slices.Contains(confidences, answer.Confidence) {
		return model.EnrichAnswer{}, fmt.Errorf("%w: unknown confidence", model.ErrInvalid)
	}
	texts := []struct {
		label string
		text  *string
		limit int
	}{
		{modelKey, &answer.Model, maxNameRunes},
		{nameKey, &answer.Name, maxNameRunes},
		{rationaleKey, &answer.Rationale, maxRationaleRunes},
	}
	for _, field := range texts {
		*field.text = strings.TrimSpace(*field.text)
		if !acceptableText(*field.text, field.limit) {
			return model.EnrichAnswer{}, fmt.Errorf("%w: %s is too long or has control characters", model.ErrInvalid, field.label)
		}
	}
	if answer.Rationale == "" {
		return model.EnrichAnswer{}, fmt.Errorf("%w: no rationale", model.ErrInvalid)
	}
	answer.Tags = usableTags(answer.Tags)
	return answer, nil
}

func acceptableText(text string, limit int) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit && !strings.ContainsFunc(text, isHidden)
}

// suggestedFacts returns what an answer adds to what is known about a device.
// It leaves out a field that the user or the device itself settled, and a value
// that a rule had already worked out. Tags add to those of the user, so they are
// never settled. When the user asked again, neither is the name.
func suggestedFacts(
	device model.Device, answer model.EnrichAnswer, own spellings, again bool, details model.Suggestion, at time.Time,
) []model.Fact {
	details.Confidence = answer.Confidence
	details.Rationale = answer.Rationale
	discovered := discoveredFacts(device.Facts)
	var facts []model.Fact
	for _, proposal := range []struct {
		field model.Field
		value string
	}{
		{model.FieldType, string(answer.Type)},
		{model.FieldModel, answer.Model},
		{model.FieldName, answer.Name},
		{model.FieldTags, strings.Join(newTags(device, answer, own), tagSeparator)},
	} {
		if !identifies(proposal.field, proposal.value) {
			continue
		}
		var known bool
		switch {
		case proposal.field == model.FieldTags: // newTags left out what is known
		case proposal.field == model.FieldName && again:
			known = strings.EqualFold(proposal.value, device.Name)
		default:
			known = isSettled(device, proposal.field) ||
				strings.EqualFold(proposal.value, strongest(discovered, proposal.field))
		}
		if known {
			continue
		}
		suggestion := details
		facts = append(facts, model.Fact{
			Field:      proposal.field,
			Value:      proposal.value,
			Source:     model.SourceAI,
			Level:      model.LevelSuggested,
			ObservedAt: at,
			Suggestion: &suggestion,
		})
	}
	return facts
}

// identifies reports whether a value says anything about the field.
func identifies(field model.Field, value string) bool {
	return value != "" && (field != model.FieldType || model.DeviceType(value) != model.TypeUnknown)
}

// isSettled reports whether the user or the device itself gave the field.
func isSettled(device model.Device, field model.Field) bool {
	return slices.ContainsFunc(device.Facts, func(fact model.Fact) bool {
		return fact.Field == field && identifies(field, fact.Value) &&
			(fact.Level == model.LevelYours || fact.Level == model.LevelStated)
	})
}
