package identity

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"udit.ca/network-atlas/internal/model"
)

func TestFacts(t *testing.T) {
	name := func(value, source string) model.Fact { return fact(model.FieldName, value, source) }
	dated := func(value string, at time.Time) model.Fact {
		result := name(value, model.SourceMDNS)
		result.ObservedAt = at
		return result
	}
	yours := model.Fact{Field: model.FieldName, Value: "Mine", Source: model.SourceUser, Level: model.LevelYours}
	tests := []struct {
		name  string
		facts []model.Fact
		want  string
	}{
		{"the newer value", []model.Fact{dated("new", start.Add(time.Hour))}, "new"},
		{"not an older one", []model.Fact{dated("old", start.Add(-time.Hour))}, "first"},
		{"the stronger source", []model.Fact{name("lookup", model.SourceDNS)}, "first"},
		{"two at once", []model.Fact{dated("b", start.Add(time.Hour)), dated("a", start.Add(time.Hour))}, "a"},
		{"not the user's to give", []model.Fact{yours}, "first"},
		{"no value", []model.Fact{name("", model.SourceUser), {Value: "x", Level: model.LevelStated}}, "first"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.observe(with(answered(macA, ipA), name("first", model.SourceMDNS)))
			h.observe(with(answered(macA, ipA), test.facts...))
			device := h.device("d1")
			expect(t, "name", device.Name, test.want)
			for _, held := range device.Facts {
				if held.Value == "" || !discovered(held) {
					t.Errorf("kept %+v", held)
				}
			}
		})
	}
}

func TestAFactTakesItsObservationsSourceAndTime(t *testing.T) {
	h := newHarness(t)
	h.observe(with(answered(macA, ipA), model.Fact{Field: model.FieldLatency, Value: "1 ms", Level: model.LevelStated}))
	held := h.device("d1").Facts[0]
	expect(t, "source", held.Source, model.SourceNmap)
	expect(t, "time", held.ObservedAt, start)
}

func TestResolved(t *testing.T) {
	at := func(value, source string, level model.Level, port int, age time.Duration) model.Fact {
		return model.Fact{
			Field: model.FieldName, Value: value, Source: source, Level: level, Port: port, ObservedAt: start.Add(-age),
		}
	}
	tests := []struct {
		name  string
		facts []model.Fact
		want  string
	}{
		{"nothing", nil, ""},
		{"never a suggestion", []model.Fact{at("ai", model.SourceAI, model.LevelSuggested, 0, 0)}, ""},
		{"the level", []model.Fact{
			at("stated", model.SourceMDNS, model.LevelStated, 0, 0),
			at("yours", model.SourceUser, model.LevelYours, 0, time.Hour),
		}, "yours"},
		{"the source", []model.Fact{
			at("other", "unlisted", model.LevelStated, 0, 0), at("dns", model.SourceDNS, model.LevelStated, 0, 0),
		}, "dns"},
		{"the time", []model.Fact{
			at("old", model.SourceBanner, model.LevelStated, 22, time.Hour),
			at("new", model.SourceBanner, model.LevelStated, 80, 0),
		}, "new"},
		{"the port", []model.Fact{
			at("high", model.SourceBanner, model.LevelStated, 80, 0),
			at("low", model.SourceBanner, model.LevelStated, 22, 0),
		}, "low"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			expect(t, "value", resolved(test.facts, model.FieldName), test.want)
		})
	}
}

func TestEvidenceHash(t *testing.T) {
	base := func() model.Device {
		return model.Device{
			Services: []model.Service{{Name: ipp, Source: model.SourceMDNS}, {Name: cast, Source: model.SourceMDNS}},
			Facts: []model.Fact{
				fact(model.FieldName, "printer", model.SourceMDNS),
				{Field: model.FieldHTTPServer, Value: "nginx", Port: 80, Source: model.SourceBanner, Level: model.LevelStated},
			},
		}
	}
	add := func(facts ...model.Fact) func(*model.Device) {
		return func(d *model.Device) { d.Facts = append(d.Facts, facts...) }
	}
	tests := []struct {
		name    string
		change  func(*model.Device)
		changed bool
	}{
		{"the order", func(d *model.Device) {
			d.Services[0], d.Services[1] = d.Services[1], d.Services[0]
			d.Facts[0], d.Facts[1] = d.Facts[1], d.Facts[0]
		}, false},
		{"latency, neighbour and type", add(fact(model.FieldLatency, "3 ms", model.SourceNmap),
			fact(model.FieldNeighbour, "STALE", model.SourceNeighbour), fact(model.FieldType, "printer", model.SourceUPnP)), false},
		{"what the user and a model said", add(
			model.Fact{Field: model.FieldName, Value: "Mine", Level: model.LevelYours},
			model.Fact{Field: model.FieldModel, Value: "Guess", Level: model.LevelSuggested}), false},
		{"a second source that agrees", add(fact(model.FieldName, "printer", model.SourceDNS)), false},
		{"times", func(d *model.Device) { d.Facts[0].ObservedAt, d.LastSeen = start, start }, false},
		{"a local socket", func(d *model.Device) {
			d.Services = append(d.Services, model.Service{Name: sshd, Source: model.SourceSockets})
		}, false},
		{"a second port of a service", func(d *model.Device) {
			d.Services = append(d.Services, model.Service{Name: ipp, Port: 631, Source: model.SourceMDNS})
		}, false},
		{"a new service", func(d *model.Device) { d.Services = append(d.Services, model.Service{Name: sshd}) }, true},
		{"a new name", func(d *model.Device) { d.Facts[0].Value = "scanner" }, true},
		{"another port", func(d *model.Device) { d.Facts[1].Port = 8080 }, true},
		{"a model", add(fact(model.FieldModel, "TS8", model.SourceUPnP)), true},
	}
	want := evidenceHash(base())
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			device := base()
			test.change(&device)
			expect(t, "changed", evidenceHash(device) != want, test.changed)
		})
	}
}

func TestWhatADeviceSaysIsStoredAtABoundedLength(t *testing.T) {
	long := strings.Repeat("é", 4*maxValueRunes)
	seen := &observation{Observation: model.Observation{
		Source: model.SourceMDNS,
		Facts:  []model.Fact{{Field: model.FieldName, Value: long, Detail: long, Level: model.LevelStated}},
		Services: []model.Service{
			{Name: long, Instance: long, Label: long, Process: long},
		},
	}}
	facts, services := cleanFacts(seen), cleanServices(seen)
	if len(facts) != 1 || len(services) != 1 {
		t.Fatalf("facts %d, services %d", len(facts), len(services))
	}
	for name, check := range map[string]struct {
		text  string
		limit int
	}{
		"value": {facts[0].Value, maxValueRunes}, "detail": {facts[0].Detail, maxTextRunes},
		"service": {services[0].Name, maxTextRunes}, "instance": {services[0].Instance, maxTextRunes},
		"label": {services[0].Label, maxTextRunes}, "process": {services[0].Process, maxTextRunes},
		"short": {bounded("é", 1), 1},
	} {
		if got := utf8.RuneCountInString(check.text); got != check.limit || !utf8.ValidString(check.text) {
			t.Errorf("%s: %d runes, want %d", name, got, check.limit)
		}
	}
}
