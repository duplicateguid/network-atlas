// Package rules works out what a device is from what is known about it, with
// the table in rules.yaml. It implements model.Classifier.
package rules

import (
	"slices"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// Classifier applies a rule table. It does not change after New, so it is safe
// for concurrent use.
type Classifier struct{ table table }

var _ model.Classifier = (*Classifier)(nil)

// New returns a Classifier with the built-in rules.
func New() (*Classifier, error) { return newClassifier(embedded) }

func newClassifier(data []byte) (*Classifier, error) {
	rules, err := load(data)
	if err != nil {
		return nil, err
	}
	return &Classifier{table: rules}, nil
}

// Classify implements model.Classifier.
func (c *Classifier) Classify(device model.Device) model.Device {
	device.Facts = slices.DeleteFunc(slices.Clone(device.Facts), func(fact model.Fact) bool {
		return fact.Source == model.SourceRules && fact.Level == model.LevelDerived
	})
	device.Facts = append(device.Facts, c.derive(evidenceOf(device))...)
	device.Services = slices.Clone(device.Services)
	for index := range device.Services {
		device.Services[index].Label = c.label(device.Services[index])
	}
	return device
}

func evidenceOf(device model.Device) evidence {
	result := evidence{gateway: device.Gateway, thisMachine: device.ThisMachine, services: device.Services}
	for _, fact := range device.Facts {
		if fact.Level != model.LevelSuggested && fact.Source != model.SourceRules {
			result.facts = append(result.facts, fact)
		}
	}
	return result
}

// derive returns at most one fact for the type and one for the name.
func (c *Classifier) derive(e evidence) []model.Fact {
	var facts []model.Fact
	at := e.newest()
	add := func(field model.Field, value, rule string) {
		given := func(fact model.Fact) bool { return fact.Field == field }
		if value == "" || slices.ContainsFunc(facts, given) {
			return
		}
		facts = append(facts, model.Fact{
			Field: field, Value: value, Source: model.SourceRules, Level: model.LevelDerived,
			ObservedAt: at, Detail: "rule " + rule,
		})
	}
	for _, rule := range c.table.Devices {
		services, applies := rule.match(e)
		if !applies {
			continue
		}
		name := rule.Name
		if rule.NameFromInstance {
			name = firstInstance(services)
		}
		add(model.FieldType, string(rule.Type), rule.ID)
		add(model.FieldName, name, rule.ID)
	}
	return facts
}

// newest is when the latest evidence was observed. Dating a derived fact by it,
// and not by the clock, gives the same fact for the same evidence.
func (e evidence) newest() time.Time {
	var newest time.Time
	for _, fact := range e.facts {
		if fact.ObservedAt.After(newest) {
			newest = fact.ObservedAt
		}
	}
	for _, service := range e.services {
		if service.LastSeen.After(newest) {
			newest = service.LastSeen
		}
	}
	return newest
}

// firstInstance is the first instance in alphabetical order, as the order of
// services carries nothing.
func firstInstance(services []model.Service) string {
	var first string
	for _, service := range services {
		if first == "" || (service.Instance != "" && service.Instance < first) {
			first = service.Instance
		}
	}
	return first
}

func (c *Classifier) label(service model.Service) string {
	// An advertised type says more than the port, which any service may use.
	advertised := strings.HasPrefix(service.Name, "_")
	for _, rule := range c.table.Services {
		if slices.ContainsFunc(rule.When, func(condition serviceCondition) bool {
			return !(advertised && len(condition.Port) > 0) && condition.match(service)
		}) {
			return rule.Label
		}
	}
	return service.Name
}
