package enrich

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const goodEntry = `{"type":"tv","model":"Model X","name":"Hall TV","tags":["cinema"],"confidence":"high","rationale":"It says so."}`

func twoDevices() model.EnrichRequest {
	return model.EnrichRequest{Devices: []model.EnrichDevice{{Key: "a1"}, {Key: "b2"}}}
}

func TestDecodeAnswers(t *testing.T) {
	for _, testCase := range []struct {
		name, output string
		want         []string // the keys answered; none means an error
	}{
		{"complete", `{"answers":{"a1":` + goodEntry + `,"b2":` + goodEntry + `}}`, []string{"a1", "b2"}},
		{"partial", `{"answers":{"b2":` + goodEntry + `}}`, []string{"b2"}},
		{"unknown id", `{"answers":{"a1":` + goodEntry + `,"z9":` + goodEntry + `}}`, []string{"a1"}},
		{"only unknown ids", `{"answers":{"z9":` + goodEntry + `}}`, nil},
		{"one entry of the wrong type", `{"answers":{"a1":"tv","b2":` + goodEntry + `}}`, []string{"b2"}},
		{"one null entry", `{"answers":{"a1":null,"b2":` + goodEntry + `}}`, []string{"b2"}},
		{"one unknown field", `{"answers":{"a1":{"run":"x","confidence":"low","rationale":"r"},"b2":` + goodEntry + `}}`, []string{"b2"}},
		{"one unknown type", `{"answers":{"a1":{"type":"toaster","confidence":"low","rationale":"r"},"b2":` + goodEntry + `}}`, []string{"b2"}},
		{"empty", ``, nil},
		{"null", `null`, nil},
		{"no JSON", `Sure! Here it is.`, nil},
		{"cut off", `{"answers":{"a1":{"type":"tv"`, nil},
		{"text after it", `{"answers":{"a1":` + goodEntry + `}} Done.`, nil},
		{"a list", `[` + goodEntry + `]`, nil},
		{"another envelope", `{"answers":{"a1":` + goodEntry + `},"note":"hi"}`, nil},
		{"oversized", `{"answers":{"a1":` + goodEntry + `}}` + strings.Repeat(" ", MaxAnswerBytes), nil},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			answers, err := DecodeAnswers([]byte(testCase.output), twoDevices())
			if (err != nil) != (testCase.want == nil) || err != nil && !errors.Is(err, model.ErrInvalid) {
				t.Fatalf("err = %v", err)
			}
			if len(answers) != len(testCase.want) {
				t.Fatalf("answers = %+v, want %v", answers, testCase.want)
			}
			for _, key := range testCase.want {
				if answers[key].Name != "Hall TV" {
					t.Errorf("%s = %+v", key, answers[key])
				}
			}
		})
	}
}

func TestCheckAnswer(t *testing.T) {
	good := model.EnrichAnswer{Type: model.TypeTV, Name: "TV", Confidence: model.ConfidenceLow, Rationale: "r"}
	for _, testCase := range []struct {
		name  string
		edit  func(*model.EnrichAnswer)
		valid bool
	}{
		{"good", func(*model.EnrichAnswer) {}, true},
		{"identifies nothing", func(a *model.EnrichAnswer) { a.Type, a.Name = "", "" }, true},
		{"longest name", func(a *model.EnrichAnswer) { a.Name = strings.Repeat("é", maxNameRunes) }, true},
		{"unknown type", func(a *model.EnrichAnswer) { a.Type = "toaster" }, false},
		{"no confidence", func(a *model.EnrichAnswer) { a.Confidence = "" }, false},
		{"unknown confidence", func(a *model.EnrichAnswer) { a.Confidence = "certain" }, false},
		{"no rationale", func(a *model.EnrichAnswer) { a.Rationale = " " }, false},
		{"long rationale", func(a *model.EnrichAnswer) { a.Rationale = strings.Repeat("r", maxRationaleRunes+1) }, false},
		{"long model", func(a *model.EnrichAnswer) { a.Model = strings.Repeat("m", maxNameRunes+1) }, false},
		{"control character", func(a *model.EnrichAnswer) { a.Name = "a\x1b[31mb" }, false},
		{"text direction override", func(a *model.EnrichAnswer) { a.Name = "a\u202eb" }, false},
		{"invalid UTF-8", func(a *model.EnrichAnswer) { a.Model = "\xff" }, false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			answer := good
			testCase.edit(&answer)
			_, err := checkAnswer(answer)
			if (err == nil) != testCase.valid || err != nil && !errors.Is(err, model.ErrInvalid) {
				t.Fatalf("err = %v, want valid %v", err, testCase.valid)
			}
		})
	}
	good.Name = "  TV "
	if got, err := checkAnswer(good); err != nil || got.Name != "TV" {
		t.Errorf("checkAnswer = %+v, %v", got, err)
	}
}

func TestAnswerSchemaListsEveryDeviceAndField(t *testing.T) {
	raw, err := AnswerSchema(twoDevices())
	if err != nil {
		t.Fatal(err)
	}
	var root schema
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	answers := root.Properties["answers"]
	if !slices.Equal(answers.Required, []string{"a1", "b2"}) || *answers.AdditionalProperties {
		t.Errorf("answers = %+v", answers)
	}
	entry := answers.Properties["b2"]
	if len(entry.Properties) != 6 || len(entry.Required) != 6 {
		t.Errorf("entry = %+v", entry)
	}
	if got := entry.Properties["type"].Enum; len(got) != len(deviceTypes) || !slices.Contains(got, "nas") {
		t.Errorf("types = %v", got)
	}
	var sample map[string]any
	if err := json.Unmarshal([]byte(goodEntry), &sample); err != nil {
		t.Fatal(err)
	}
	for name := range sample {
		if _, listed := entry.Properties[name]; !listed {
			t.Errorf("the schema lacks %s, which DecodeAnswers accepts", name)
		}
	}
}

func TestSuggestedFacts(t *testing.T) {
	at := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	answer := model.EnrichAnswer{
		Type: model.TypeTV, Model: "Model X", Name: "Hall TV", Confidence: model.ConfidenceHigh, Rationale: "It says so.",
	}
	for _, testCase := range []struct {
		name  string
		facts []model.Fact
		edit  func(*model.EnrichAnswer)
		want  []model.Field
	}{
		{"nothing known", nil, nil, []model.Field{model.FieldType, model.FieldModel, model.FieldName}},
		{"stated name", []model.Fact{fact(model.FieldName, "TV", model.SourceMDNS, model.LevelStated)}, nil,
			[]model.Field{model.FieldType, model.FieldModel}},
		{"your type", []model.Fact{fact(model.FieldType, "phone", model.SourceUser, model.LevelYours)}, nil,
			[]model.Field{model.FieldModel, model.FieldName}},
		{"your type is unknown", []model.Fact{fact(model.FieldType, "unknown", model.SourceUser, model.LevelYours)}, nil,
			[]model.Field{model.FieldType, model.FieldModel, model.FieldName}},
		{"other derived type", []model.Fact{fact(model.FieldType, "phone", model.SourceRules, model.LevelDerived)}, nil,
			[]model.Field{model.FieldType, model.FieldModel, model.FieldName}},
		{"same derived type", []model.Fact{fact(model.FieldType, "tv", model.SourceRules, model.LevelDerived)}, nil,
			[]model.Field{model.FieldModel, model.FieldName}},
		{"cannot tell", nil, func(a *model.EnrichAnswer) { a.Type, a.Model, a.Name = model.TypeUnknown, "", "" }, nil},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			answer := answer
			if testCase.edit != nil {
				testCase.edit(&answer)
			}
			var got []model.Field
			details := model.Suggestion{CLI: "claude", Model: "haiku", EvidenceHash: "h"}
			for _, fact := range suggestedFacts(model.Device{Facts: testCase.facts}, answer, nil, false, details, at) {
				got = append(got, fact.Field)
				want := model.Suggestion{CLI: "claude", Model: "haiku", EvidenceHash: "h", Confidence: "high", Rationale: "It says so."}
				if *fact.Suggestion != want || fact.Level != model.LevelSuggested || fact.Source != model.SourceAI || !fact.ObservedAt.Equal(at) {
					t.Errorf("fact = %+v, %+v", fact, *fact.Suggestion)
				}
			}
			if !slices.Equal(got, testCase.want) {
				t.Errorf("fields = %v, want %v", got, testCase.want)
			}
		})
	}
}
