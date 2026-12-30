package enrich

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"udit.ca/network-atlas/internal/enrich/enrichtest"
	"udit.ca/network-atlas/internal/model"
)

func yourTags(tags ...string) model.Fact {
	return fact(model.FieldTags, strings.Join(tags, tagSeparator), model.SourceUser, model.LevelYours)
}

// answerWith makes every answer carry the name and the tags.
func (h *harness) answerWith(name string, tags ...string) {
	h.enricher.Reply = func(_ context.Context, request model.EnrichRequest) (model.EnrichResult, error) {
		result := enrichtest.Answer(request)
		for key, answer := range result.Answers {
			answer.Name, answer.Tags = name, tags
			result.Answers[key] = answer
		}
		return result, nil
	}
}

// suggested returns the values that wait for the user about a field.
func (h *harness) suggested(id string, field model.Field) []string {
	var values []string
	for _, fact := range h.store.suggestions(id) {
		if fact.Field == field {
			values = append(values, fact.Value)
		}
	}
	return values
}

func TestCheckAnswerKeepsUsableTags(t *testing.T) {
	longest := strings.Repeat("é", maxTagRunes)
	for name, test := range map[string]struct{ given, want []string }{
		"none":              {nil, nil},
		"trimmed":           {[]string{" cinema "}, []string{"cinema"}},
		"blank":             {[]string{"", "  ", "-_", "cinema"}, []string{"cinema"}},
		"longest":           {[]string{longest, longest + "é"}, []string{longest}},
		"repeated":          {[]string{"smart home", "Smart-Home", "smart_home", "hall"}, []string{"smart home", "hall"}},
		"comma":             {[]string{"hall,cinema", "attic"}, []string{"attic"}},
		"hidden characters": {[]string{"a\x1bb", "a\u200bb", "a\u202eb", "a\ufe0fb", "a\nb", "\xff"}, nil},
		"too many":          {[]string{"a,b", "one", "two", "three"}, []string{"one", "two"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := checkAnswer(model.EnrichAnswer{Confidence: model.ConfidenceLow, Rationale: "r", Tags: test.given})
			if err != nil || !slices.Equal(got.Tags, test.want) {
				t.Errorf("tags = %q, %v, want %q", got.Tags, err, test.want)
			}
		})
	}
}

func TestDecodeAnswersWithoutTags(t *testing.T) {
	const entry = `{"answers":{"a1":{"type":"tv","confidence":"high","rationale":"r"%s}}}`
	for _, tags := range []string{"", `,"tags":[]`, `,"tags":null`, `,"tags":["a,b"]`} {
		answers, err := DecodeAnswers(fmt.Appendf(nil, entry, tags), twoDevices())
		if err != nil || len(answers["a1"].Tags) != 0 {
			t.Errorf("%q: answers = %+v, %v", tags, answers, err)
		}
	}
}

func TestSchemaAsksForTags(t *testing.T) {
	raw, err := AnswerSchema(oneDevice())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"maxItems":2`, `"items":{"type":"string"`, `"maxLength":30`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the schema lacks %s: %s", want, raw)
		}
	}
	// The instruction spells the limits out.
	if want := fmt.Sprintf("at most %d tags of at most %d characters", maxTags, maxTagRunes); !strings.Contains(instruction, want) {
		t.Errorf("the instruction does not say %q", want)
	}
}

func TestSuggestedTags(t *testing.T) {
	numbered := func(count int) []string {
		var tags []string
		for index := range count {
			tags = append(tags, fmt.Sprintf("t%d", index))
		}
		return tags
	}
	own := ownSpellings([]model.Device{
		{Facts: []model.Fact{yourTags("smart-home", "Attic")}},
		{Facts: []model.Fact{yourTags("Smart Home"), fact(model.FieldTags, "HALL", model.SourceAI, model.LevelSuggested)}},
	})
	for name, test := range map[string]struct {
		device model.Device
		own    spellings
		tags   []string
		want   string
	}{
		"both in one":        {model.Device{}, own, []string{"cinema", "hall"}, "cinema,hall"},
		"your spelling":      {model.Device{}, own, []string{"SMART_home", "attic"}, "smart-home,Attic"},
		"added to yours":     {model.Device{Tags: []string{"smart home"}, Facts: []model.Fact{yourTags("smart home")}}, own, []string{"Smart-Home", "hall"}, "hall"},
		"the type":           {model.Device{Type: model.TypeSpeaker}, own, []string{"Speaker"}, ""},
		"the vendor":         {model.Device{Vendor: "Example Works"}, own, []string{"example-works", "hall"}, "hall"},
		"the model and name": {model.Device{Model: "Box 5", Name: "Den box"}, own, []string{"box5", "den_box"}, ""},
		"the proposed type":  {model.Device{}, own, []string{"TV", "Hall-TV"}, ""},
		"room for two":       {model.Device{Tags: numbered(model.MaxTags - maxTags - 1)}, own, []string{"hall"}, "hall"},
		"no room":            {model.Device{Tags: numbered(model.MaxTags - maxTags)}, own, []string{"hall"}, ""},
		"unreadable tags":    {model.Device{}, nil, []string{"hall"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			answer := model.EnrichAnswer{Type: model.TypeTV, Name: "Hall TV", Tags: test.tags, Confidence: model.ConfidenceLow}
			var got []string
			for _, fact := range suggestedFacts(test.device, answer, test.own, false, model.Suggestion{}, time.Time{}) {
				if fact.Field == model.FieldTags {
					got = append(got, fact.Value)
				}
			}
			if strings.Join(got, "|") != test.want {
				t.Errorf("tags = %q, want %q", got, test.want)
			}
		})
	}
}

// The tags of the user are matched after the answer. No request holds them, not
// even one that asks again.
func TestTagsStayOnThisMachine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tagged := func(id, tag string) model.Device {
			device := newDevice(id)
			device.Facts = append(device.Facts, yourTags(tag, "smart-home"))
			return device
		}
		h := newHarness(t, tagged("d1", "secret-one"), tagged("d2", "secret-two"), newDevice("d3"))
		h.answerWith("Hall TV", "Secret One", "smart home")
		h.runNow(t)
		if err := h.RunDevice(t.Context(), "d1"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		h.expectRequests(t, 2)
		for _, request := range h.enricher.Requests() {
			prompt, err := buildPrompt(request, false)
			if err != nil {
				t.Fatal(err)
			}
			if key := tagKey(prompt); strings.Contains(key, "secret") || strings.Contains(key, "smarthome") {
				t.Errorf("the prompt holds a tag: %s", prompt)
			}
		}
		for id, want := range map[string][]string{"d1": nil, "d2": {"secret-one"}, "d3": {"secret-one,smart-home"}} {
			if got := h.suggested(id, model.FieldTags); !slices.Equal(got, want) {
				t.Errorf("%s: tags = %q, want %q", id, got, want)
			}
		}
	})
}

// Without the user's spelling, a tag could end up twice.
func TestUnreadableTagsSuggestNone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		release := h.holdAnswers()
		h.runNow(t)
		h.store.fail("Devices", errTest)
		release()
		synctest.Wait()
		h.store.fail("Devices", nil)
		if got := h.suggested("d1", model.FieldTags); got != nil || !strings.Contains(h.log.String(), "reading the tags") {
			t.Errorf("tags = %q, log = %s", got, h.log)
		}
		h.expectStatus(t, "d1", model.EnrichmentSuggested)
	})
}
