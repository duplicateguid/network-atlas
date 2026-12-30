package rules

import (
	"slices"

	"udit.ca/network-atlas/internal/model"
)

var (
	nameFields   = []model.Field{model.FieldName, model.FieldHostname}
	vendorFields = []model.Field{model.FieldVendor}
	modelFields  = []model.Field{model.FieldModel}
	upnpFields   = []model.Field{model.FieldUPnPType}
	bannerFields = []model.Field{
		model.FieldSSHBanner, model.FieldHTTPTitle, model.FieldHTTPServer, model.FieldTLSSubject,
	}
)

// evidence is what the rules may look at.
type evidence struct {
	gateway, thisMachine bool
	facts                []model.Fact
	services             []model.Service
}

// match reports whether the rule applies, with the services that the condition
// that holds is about.
func (r deviceRule) match(e evidence) ([]model.Service, bool) {
	for _, condition := range r.Unless {
		if _, holds := condition.match(e); holds {
			return nil, false
		}
	}
	for _, condition := range r.When {
		if services, holds := condition.match(e); holds {
			return services, true
		}
	}
	return nil, false
}

func (c deviceCondition) match(e evidence) ([]model.Service, bool) {
	if (c.Gateway && !e.gateway) || (c.ThisMachine && !e.thisMachine) {
		return nil, false
	}
	if !e.says(vendorFields, c.Vendor) || !e.says(modelFields, c.Model) || !e.says(nameFields, c.Name) ||
		!e.says(upnpFields, c.UPnP) || !e.says(bannerFields, c.Banner) {
		return nil, false
	}
	if c.serviceCondition.empty() {
		return nil, true
	}
	var services []model.Service
	for _, service := range e.services {
		if c.serviceCondition.match(service) {
			services = append(services, service)
		}
	}
	return services, len(services) > 0
}

func (c serviceCondition) match(service model.Service) bool {
	return anyMatch(c.Service, service.Name) && anyMatch(c.Instance, service.Instance) &&
		(len(c.Port) == 0 || slices.Contains(c.Port, service.Port))
}

// says reports whether a fact about one of the fields matches.
func (e evidence) says(fields []model.Field, patterns []pattern) bool {
	return len(patterns) == 0 || slices.ContainsFunc(e.facts, func(fact model.Fact) bool {
		return slices.Contains(fields, fact.Field) && anyMatch(patterns, fact.Value)
	})
}

// anyMatch holds for any text when there are no patterns.
func anyMatch(patterns []pattern, text string) bool {
	return len(patterns) == 0 || slices.ContainsFunc(patterns, func(p pattern) bool {
		return p.expression.MatchString(text)
	})
}
