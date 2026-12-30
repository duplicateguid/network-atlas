package rules

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/parse"
)

const (
	castType   = "_googlecast._tcp"
	webOSName  = "[LG] webOS TV OLED65"
	lgInstance = "LG webOS TV OLED65"
	nestHub    = "Google Nest Hub"
	eero       = "eero"
)

var observed = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func builtIn(t *testing.T) *Classifier {
	t.Helper()
	classifier, err := New()
	if err != nil {
		t.Fatal(err)
	}
	return classifier
}

func stated(field model.Field, value string) model.Fact {
	return model.Fact{Field: field, Value: value, Source: model.SourceMDNS, Level: model.LevelStated, ObservedAt: observed}
}

func with(facts ...model.Fact) model.Device { return model.Device{Facts: facts} }

func gateway(facts ...model.Fact) model.Device { return model.Device{Gateway: true, Facts: facts} }

func offering(services ...model.Service) model.Device { return model.Device{Services: services} }

// derived is the value that the rules give a field.
func derived(device model.Device, field model.Field) string {
	for _, fact := range device.Facts {
		if fact.Field == field && fact.Source == model.SourceRules {
			return fact.Value
		}
	}
	return ""
}

func TestDevices(t *testing.T) {
	const gatewayName = "Gateway"
	tests := []struct {
		name     string
		device   model.Device
		kind     model.DeviceType
		wantName string
	}{
		{"nothing known", model.Device{}, "", ""},
		{"no rule", with(stated(model.FieldVendor, "Espressif")), "", ""},
		{"this machine", model.Device{ThisMachine: true}, model.TypeComputer, ""},
		{"nest hub", with(stated(model.FieldModel, nestHub)), model.TypeDisplay, ""},
		{"nest mini", with(stated(model.FieldModel, "Google Nest Mini")), model.TypeSpeaker, ""},
		{"other nest", with(stated(model.FieldModel, "Nest Audio")), "", ""},
		{"nest named after a tv", with(stated(model.FieldName, "Below the TV"), stated(model.FieldModel, nestHub)), model.TypeDisplay, ""},
		{"webos instance", offering(model.Service{Name: castType, Instance: lgInstance}), model.TypeTV, lgInstance},
		{"webos name", with(stated(model.FieldName, webOSName)), model.TypeTV, ""},
		{"webos hostname", with(stated(model.FieldHostname, "lgwebostv.local")), model.TypeTV, ""},
		{"oled model", with(stated(model.FieldModel, "OLED65C1")), model.TypeTV, ""},
		{"tv model", with(stated(model.FieldModel, "Smart TV")), model.TypeTV, ""},
		{"tv within a word", with(stated(model.FieldModel, "Smartvac")), "", ""},
		{"eero name", with(stated(model.FieldName, "Hall Eero")), model.TypeRouter, ""},
		{"eero vendor", with(stated(model.FieldVendor, eero)), model.TypeRouter, ""},
		{"eero gateway service", offering(model.Service{Name: "_eerogw._tcp"}), model.TypeRouter, ""},
		{"eero gateway", gateway(stated(model.FieldHostname, "eero.local")), model.TypeRouter, ""},
		{"eero gateway by vendor", gateway(stated(model.FieldVendor, eero)), model.TypeRouter, gatewayName},
		{"other gateway", gateway(stated(model.FieldHostname, "router.lan")), model.TypeRouter, gatewayName},
		{"canon vendor", with(stated(model.FieldVendor, "Canon Inc.")), model.TypePeripheral, ""},
		{"canon name", with(stated(model.FieldHostname, "Canon1234.local")), model.TypePeripheral, ""},
		{"upnp gateway", with(stated(model.FieldUPnPType, "urn:schemas-upnp-org:device:InternetGatewayDevice:1")), model.TypeRouter, ""},
		{"upnp printer", with(stated(model.FieldUPnPType, "urn:schemas-upnp-org:device:Printer:1"), stated(model.FieldVendor, "Canon")), model.TypePrinter, ""},
		{"ssh banner", with(stated(model.FieldSSHBanner, "SSH-2.0-ROSSSH")), model.TypeRouter, ""},
		{"value on several ports", with(
			model.Fact{Field: model.FieldModel, Value: "Bridge", Level: model.LevelStated, Port: 80},
			model.Fact{Field: model.FieldModel, Value: nestHub, Level: model.LevelStated, Port: 8009}), model.TypeDisplay, ""},
	}
	classifier := builtIn(t)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := classifier.Classify(test.device)
			if kind := derived(got, model.FieldType); kind != string(test.kind) {
				t.Errorf("type = %q, want %q", kind, test.kind)
			}
			if name := derived(got, model.FieldName); name != test.wantName {
				t.Errorf("name = %q, want %q", name, test.wantName)
			}
		})
	}
}

func TestLabels(t *testing.T) {
	tests := []struct {
		name    string
		service model.Service
		want    string
	}{
		{"mdns type", model.Service{Name: castType, Port: 8009}, "Google Cast"},
		{"mdns type without a rule", model.Service{Name: "_other._tcp", Instance: "Shown", Port: 22}, "_other._tcp"},
		{"printer on the port of cups", model.Service{Name: "_ipp._tcp", Port: 631}, "IPP"},
		{"mdns type listed with a port", model.Service{Name: "_smb._tcp", Port: 445}, "Samba"},
		{"socket by port", model.Service{Name: "tcp/22", Port: 22}, "SSH"},
		{"socket of a process by port", model.Service{Name: "sshd", Process: "sshd", Port: 22}, "SSH"},
		{"socket by process", model.Service{Name: "arc", Process: "arc", Port: 4000}, "Arcanum"},
		{"port before process", model.Service{Name: "arc", Process: "arc", Port: 8096}, "Jellyfin"},
		{"socket without a rule", model.Service{Name: "tcp/4000", Port: 4000}, "tcp/4000"},
		{"earlier label is replaced", model.Service{Name: "nginx", Label: "Old", Port: 81}, "nginx"},
	}
	classifier := builtIn(t)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := classifier.Classify(offering(test.service))
			if label := got.Services[0].Label; label != test.want {
				t.Errorf("label = %q, want %q", label, test.want)
			}
		})
	}
}

func TestIgnoredEvidence(t *testing.T) {
	tests := []struct {
		name   string
		device model.Device
	}{
		{"suggested", with(model.Fact{Field: model.FieldModel, Value: nestHub, Source: model.SourceAI, Level: model.LevelSuggested})},
		{"earlier rule", with(model.Fact{Field: model.FieldName, Value: webOSName, Source: model.SourceRules, Level: model.LevelDerived})},
		{"resolved fields", model.Device{Name: webOSName, Model: nestHub, Vendor: eero, Hostname: "eero.local", Type: model.TypeTV}},
	}
	classifier := builtIn(t)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := classifier.Classify(test.device)
			if kind, name := derived(got, model.FieldType), derived(got, model.FieldName); kind != "" || name != "" {
				t.Errorf("type = %q, name = %q, want none", kind, name)
			}
		})
	}
}

func TestClassifyKeepsWhatItIsGiven(t *testing.T) {
	stale := model.Fact{Field: model.FieldType, Value: string(model.TypePhone), Source: model.SourceRules, Level: model.LevelDerived}
	other := []model.Fact{
		stated(model.FieldModel, nestHub),
		{Field: model.FieldType, Value: "lamp", Source: model.SourceUser, Level: model.LevelYours},
		{Field: model.FieldType, Value: "tv", Source: model.SourceAI, Level: model.LevelSuggested, ObservedAt: observed.Add(9 * time.Hour)},
	}
	build := func() model.Device {
		return model.Device{
			Facts:    append([]model.Fact{stale}, other...),
			Services: []model.Service{{Name: castType, LastSeen: observed.Add(time.Hour)}},
		}
	}
	given := build()
	classifier := builtIn(t)
	got := classifier.Classify(given)
	if !reflect.DeepEqual(given, build()) {
		t.Errorf("the device given was changed: %+v", given)
	}
	want := append(slices.Clone(other), model.Fact{
		Field: model.FieldType, Value: string(model.TypeDisplay), Source: model.SourceRules, Level: model.LevelDerived,
		ObservedAt: observed.Add(time.Hour), Detail: "rule nest-hub",
	})
	if !reflect.DeepEqual(got.Facts, want) {
		t.Errorf("facts = %+v, want %+v", got.Facts, want)
	}
	if again := classifier.Classify(got); !reflect.DeepEqual(again, got) {
		t.Errorf("a second run changed the device: %+v", again)
	}
}

func TestInstanceDoesNotDependOnOrder(t *testing.T) {
	services := []model.Service{
		{Name: "_b._tcp", Instance: "B LG webOS TV"}, {Name: "_a._tcp", Instance: "A LG webOS TV"}, {Name: "_c._tcp", Instance: "Another"},
	}
	classifier := builtIn(t)
	for range 2 {
		if name := derived(classifier.Classify(offering(services...)), model.FieldName); name != "A LG webOS TV" {
			t.Errorf("name = %q", name)
		}
		slices.Reverse(services)
	}
}

// TestParsedCaptures runs the rules on what the parsers make of tool output.
func TestParsedCaptures(t *testing.T) {
	const mdns = "= eth0 IPv4 LG webOS TV OLED65 _airplay._tcp local\n" +
		"   hostname = [lgwebostv.local]\n   address = [192.168.50.9]\n   port = [7000]\n   txt = []\n"
	const sockets = "tcp LISTEN 0 10 0.0.0.0:22 0.0.0.0:*\n" +
		"tcp LISTEN 0 10 127.0.0.1:4000 0.0.0.0:* users:((\"kimi-code\",pid=1,fd=1))\n"
	capture := parse.Capture{Tier: model.TierInventory, At: observed}
	classifier := builtIn(t)

	tv := parse.MDNS(mdns, capture)[0]
	got := classifier.Classify(model.Device{Facts: tv.Facts, Services: tv.Services})
	if derived(got, model.FieldType) != string(model.TypeTV) || derived(got, model.FieldName) != lgInstance ||
		got.Services[0].Label != "AirPlay" {
		t.Errorf("tv = %+v", got)
	}

	machine := parse.Sockets(sockets, capture)[0]
	got = classifier.Classify(model.Device{ThisMachine: true, Services: machine.Services})
	if got.Services[0].Label != "SSH" || got.Services[1].Label != "Kimi Code" {
		t.Errorf("services = %+v", got.Services)
	}
}
