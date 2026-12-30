package rules

import (
	"errors"
	"testing"

	"udit.ca/network-atlas/internal/model"
)

func TestLoadRefuses(t *testing.T) {
	tests := []struct {
		name, text string
		want       error // nil when any error will do
	}{
		{"nothing", "", nil},
		{"unknown key", "devices: [{id: a, when: [{colour: [red]}], type: tv}]", nil},
		{"device key in a service rule", "services: [{label: A, when: [{vendor: [a]}]}]", nil},
		{"pattern that is a list", "devices: [{id: a, when: [{name: [[a]]}], type: tv}]", nil},
		{"no id", "devices: [{when: [{gateway: true}], type: tv}]", errUnnamed},
		{"no outcome", "devices: [{id: a, when: [{gateway: true}]}]", errNoOutcome},
		{"two names", "devices: [{id: a, when: [{gateway: true}], name: A, name_from_instance: true}]", errTwoNames},
		{"no condition", "devices: [{id: a, type: tv}]", errNoWhen},
		{"empty condition", "devices: [{id: a, when: [{}], type: tv}]", errEmpty},
		{"empty exception", "devices: [{id: a, when: [{gateway: true}], unless: [{name: []}], type: tv}]", errEmpty},
		{"no label", "services: [{when: [{port: [1]}]}]", errNoOutcome},
		{"label without a condition", "services: [{label: A}]", errNoWhen},
		{"label with an empty condition", "services: [{label: A, when: [{}]}]", errEmpty},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			classifier, err := newClassifier([]byte(test.text))
			if err == nil || classifier != nil {
				t.Fatalf("classifier = %v, error = %v", classifier, err)
			}
			if test.want != nil && !errors.Is(err, test.want) {
				t.Errorf("error = %v, want %v", err, test.want)
			}
		})
	}
}

// TestConditionKeysAreJoined checks that a condition needs all of its keys, and
// its service keys on one service.
func TestConditionKeysAreJoined(t *testing.T) {
	const text = `
devices:
  - {id: a, when: [{vendor: [Acme], service: [web], port: [80, 81]}], type: nas}`
	classifier, err := newClassifier([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	acme := stated(model.FieldVendor, "ACME")
	web := model.Service{Name: "web", Port: 81}
	tests := []struct {
		name   string
		device model.Device
		want   string
	}{
		{"all", model.Device{Facts: []model.Fact{acme}, Services: []model.Service{web}}, "nas"},
		{"no vendor", offering(web), ""},
		{"no service", with(acme), ""},
		{"split over two services", model.Device{Facts: []model.Fact{acme}, Services: []model.Service{
			{Name: "web", Port: 8000}, {Name: "other", Port: 80},
		}}, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := derived(classifier.Classify(test.device), model.FieldType); got != test.want {
				t.Errorf("type = %q, want %q", got, test.want)
			}
		})
	}
}
