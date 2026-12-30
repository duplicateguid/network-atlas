package identity

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"udit.ca/network-atlas/internal/model"
)

// hashedFields are the fields whose stated and derived facts make up the
// evidence hash, as model.Device.EvidenceHash lists them.
var hashedFields = []model.Field{
	model.FieldName, model.FieldHostname, model.FieldVendor, model.FieldModel, model.FieldPrivateMAC,
	model.FieldUPnPType, model.FieldSSHBanner, model.FieldHTTPTitle, model.FieldHTTPServer,
	model.FieldTLSSubject,
}

// discovered reports whether discovery owns a fact, rather than the user or a
// model.
func discovered(fact model.Fact) bool {
	return fact.Level == model.LevelStated || fact.Level == model.LevelDerived
}

type factID struct {
	field  model.Field
	source string
	level  model.Level
	port   int
}

func identifyFact(fact model.Fact) factID {
	return factID{fact.Field, fact.Source, fact.Level, fact.Port}
}

// putFact adds a fact, or replaces the one of the same kind unless that one was
// observed later.
func putFact(facts []model.Fact, fact model.Fact) []model.Fact {
	index := slices.IndexFunc(facts, func(held model.Fact) bool { return identifyFact(held) == identifyFact(fact) })
	if index < 0 {
		return append(facts, fact)
	}
	if !fact.ObservedAt.Before(facts[index].ObservedAt) {
		fact.ID = facts[index].ID
		facts[index] = fact
	}
	return facts
}

// foldFacts takes the facts of a batch. Of two that were observed at once, the
// smaller value stays, so that the order of a batch does not matter.
func foldFacts(d *draft) {
	var batch []model.Fact
	for _, one := range d.batch {
		batch = append(batch, one.Facts...)
	}
	slices.SortStableFunc(batch, func(a, b model.Fact) int {
		return cmp.Or(a.ObservedAt.Compare(b.ObservedAt), cmp.Compare(b.Value, a.Value))
	})
	for _, fact := range batch {
		d.after.Facts = putFact(d.after.Facts, fact)
	}
}

// resolved is the value that wins for a field by model.LevelPrecedence, never a
// suggestion.
func resolved(facts []model.Fact, field model.Field) string {
	var candidates []model.Fact
	for _, fact := range facts {
		if fact.Field == field && fact.Level != model.LevelSuggested && fact.Value != "" {
			candidates = append(candidates, fact)
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	return slices.MinFunc(candidates, func(a, b model.Fact) int {
		return cmp.Or(
			cmp.Compare(precedence(model.LevelPrecedence, a.Level), precedence(model.LevelPrecedence, b.Level)),
			cmp.Compare(precedence(model.SourcePrecedence, a.Source), precedence(model.SourcePrecedence, b.Source)),
			b.ObservedAt.Compare(a.ObservedAt),
			cmp.Compare(a.Port, b.Port),
		)
	}).Value
}

// precedence is the position of item in order, or after all of them.
func precedence[T comparable](order []T, item T) int {
	if index := slices.Index(order, item); index >= 0 {
		return index
	}
	return len(order)
}

type hashedFact struct {
	Field model.Field
	Port  int
	Value string
}

// evidenceHash is the hash that model.Device.EvidenceHash describes. A fact
// that two sources agree on counts once.
func evidenceHash(device model.Device) string {
	names := []string{}
	for _, service := range device.Services {
		if service.Source != model.SourceSockets {
			names = append(names, service.Name)
		}
	}
	slices.Sort(names)
	facts := []hashedFact{}
	for _, fact := range device.Facts {
		if discovered(fact) && slices.Contains(hashedFields, fact.Field) {
			facts = append(facts, hashedFact{fact.Field, fact.Port, fact.Value})
		}
	}
	slices.SortFunc(facts, func(a, b hashedFact) int {
		return cmp.Or(cmp.Compare(a.Field, b.Field), cmp.Compare(a.Port, b.Port), cmp.Compare(a.Value, b.Value))
	})
	// Strings and integers always encode.
	encoded, _ := json.Marshal(struct {
		Services []string
		Facts    []hashedFact
	}{slices.Compact(names), slices.Compact(facts)})
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}
