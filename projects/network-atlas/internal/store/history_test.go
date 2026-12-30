package store

import (
	"path/filepath"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const day = 24 * time.Hour

func TestChanges(t *testing.T) {
	s := openTest(t)
	service := model.Service{Name: "http", Port: 80, Binds: []string{"0.0.0.0"}, FirstSeen: testNow}
	given := []model.Change{
		{
			ID: "ignored", At: testNow.Add(-2 * time.Hour), Kind: model.ChangeJoined, DeviceID: routerID,
			SeenBy: []string{model.SourceNmap}, ThisMachine: true,
		},
		{At: testNow, Kind: model.ChangeServiceAdded, DeviceID: routerID, Service: &service, Address: routerIP},
		{At: testNow, Kind: model.ChangeCameBack, DeviceID: printerID, DeviceName: "given", Vendor: "given", AwaySeconds: 60},
		{At: testNow.Add(-time.Hour), Kind: model.ChangeAddressChanged, DeviceID: routerID, From: "a", To: "b"},
	}
	recorded := apply(t, s, model.Update{
		Devices: []model.Device{router(stated(model.FieldHostname, "gw.local")), printer()}, Changes: given,
	})
	joined, added, back, moved := recorded[0], recorded[1], recorded[2], recorded[3]
	if joined.ID == "ignored" || joined.ID == added.ID || joined.DeviceName != "gw.local" || back.DeviceName != "given" {
		t.Errorf("recorded = %+v", recorded)
	}
	hour := testNow.Add(-time.Hour)
	for name, test := range map[string]struct {
		filter model.ChangeFilter
		want   []model.Change
	}{
		"all, newest first": {model.ChangeFilter{}, []model.Change{back, added, moved, joined}},
		"one device":        {model.ChangeFilter{DeviceID: printerID}, []model.Change{back}},
		"unknown device":    {model.ChangeFilter{DeviceID: unknownID}, []model.Change{}},
		"kinds": {
			model.ChangeFilter{Kinds: []model.ChangeKind{model.ChangeJoined, model.ChangeAddressChanged}},
			[]model.Change{moved, joined},
		},
		"since":  {model.ChangeFilter{Since: hour}, []model.Change{back, added, moved}},
		"until":  {model.ChangeFilter{Until: hour}, []model.Change{moved, joined}},
		"limit":  {model.ChangeFilter{Limit: 1}, []model.Change{back}},
		"at all": {model.ChangeFilter{DeviceID: routerID, Since: hour, Until: hour, Limit: 5}, []model.Change{moved}},
	} {
		t.Run(name, func(t *testing.T) {
			wantEqual(t, "changes", read(t, s.Changes, test.filter), test.want)
		})
	}
}

func TestChangesFollowTheNameOfTheDevice(t *testing.T) {
	s := openTest(t)
	apply(t, s, model.Update{
		Devices: []model.Device{router()}, Changes: []model.Change{{Kind: model.ChangeJoined, DeviceID: routerID}},
	})
	want := func(name string) {
		t.Helper()
		if got := read(t, s.Changes, model.ChangeFilter{})[0].DeviceName; got != name {
			t.Errorf("name = %q, want %q", got, name)
		}
	}
	want(routerIP)
	applyDevices(t, s, router(stated(model.FieldName, "Gateway")))
	want("Gateway")
	must(t, s.DeleteDevice(t.Context(), routerID))
	want(routerIP)
}

func TestSightings(t *testing.T) {
	s := openTest(t)
	early, late := sightingOf(routerID, testNow.Add(-time.Hour)), sightingOf(routerID, testNow)
	heard := model.Sighting{
		DeviceID: printerID, At: testNow.Add(-time.Minute), Tier: model.TierListen, Source: model.SourceMDNS,
		Reach: model.ReachAdvertised,
	}
	update := model.Update{Devices: []model.Device{router(), printer()}, Sightings: []model.Sighting{late, early, heard, late}}
	apply(t, s, update)
	apply(t, s, update) // as when a run is imported again
	for name, test := range map[string]struct {
		filter model.SightingFilter
		want   []model.Sighting
	}{
		"all, oldest first": {model.SightingFilter{}, []model.Sighting{early, heard, late}},
		"one device":        {model.SightingFilter{DeviceID: routerID}, []model.Sighting{early, late}},
		"one tier":          {model.SightingFilter{Tier: model.TierListen}, []model.Sighting{heard}},
		"since":             {model.SightingFilter{Since: heard.At}, []model.Sighting{heard, late}},
		"until":             {model.SightingFilter{Until: heard.At}, []model.Sighting{early, heard}},
	} {
		t.Run(name, func(t *testing.T) {
			wantEqual(t, "sightings", read(t, s.Sightings, test.filter), test.want)
		})
	}
}

func TestPruneSightings(t *testing.T) {
	s := openTest(t)
	apply(t, s, model.Update{Devices: []model.Device{router()}, Sightings: []model.Sighting{
		sightingOf(routerID, testNow.Add(-day)), sightingOf(routerID, testNow.Add(-time.Hour)), sightingOf(routerID, testNow),
	}})
	for _, want := range []int{1, 0} {
		count, err := s.PruneSightings(t.Context(), testNow.Add(-time.Hour))
		must(t, err)
		if count != want {
			t.Errorf("pruned %d, want %d", count, want)
		}
	}
}

// Retention applies on Apply, and on Open for what expired in the meantime.
func TestRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	now := testNow
	clock := WithClock(func() time.Time { return now })
	s := openAt(t, path, clock)
	apply(t, s, model.Update{
		Devices: []model.Device{router()},
		Sightings: []model.Sighting{
			sightingOf(routerID, now.Add(-SightingRetention-time.Second)), sightingOf(routerID, now.Add(-SightingRetention)),
			sightingOf(routerID, now),
		},
		Changes: []model.Change{{At: now.Add(-1000 * day), Kind: model.ChangeJoined, DeviceID: routerID}},
	})
	count := func(want int) {
		t.Helper()
		if got := len(read(t, s.Sightings, model.SightingFilter{})); got != want {
			t.Errorf("%d sightings, want %d", got, want)
		}
		if got := len(read(t, s.Changes, model.ChangeFilter{})); got != 1 {
			t.Errorf("%d changes, want the old one", got)
		}
	}
	count(2)
	now = now.Add(day)
	apply(t, s, model.Update{})
	count(1)
	must(t, s.Close())
	now = now.Add(SightingRetention)
	s = openAt(t, path, clock)
	count(0)
}

func TestEvidenceKeepsTheLatestOfEachSource(t *testing.T) {
	s := openTest(t)
	upnp := model.Evidence{
		Source: model.SourceUPnP, SourceFile: "upnp.xml", Tier: model.TierInventory, ObservedAt: testNow, Text: "xml",
	}
	latest := evidenceAt(testNow, "latest")
	for _, items := range [][]model.Evidence{
		{evidenceAt(testNow.Add(-time.Hour), "first"), upnp},
		{latest},
		{evidenceAt(testNow.Add(-2*time.Hour), "from an imported run")},
		{
			{Source: model.SourceMetadata, ObservedAt: testNow, Text: "User: someone"},
			{Source: model.SourceIP, SourceFile: "run/metadata.txt", ObservedAt: testNow, Text: "User: someone"},
		},
	} {
		apply(t, s, model.Update{
			Devices: []model.Device{router()}, Evidence: map[string][]model.Evidence{routerID: items},
		})
	}
	wantEqual(t, "evidence", read(t, s.Evidence, routerID), []model.Evidence{latest, upnp})
}

func TestEvidenceExpiresWithRawCaptures(t *testing.T) {
	now := testNow
	s := openAt(t, filepath.Join(t.TempDir(), FileName), WithClock(func() time.Time { return now }))
	stored := func() int {
		t.Helper()
		var rows int
		must(t, s.reader.QueryRowContext(t.Context(), "SELECT count(*) FROM evidence").Scan(&rows))
		return rows
	}
	named := router(stated(model.FieldName, "Gateway"))
	apply(t, s, model.Update{
		Devices: []model.Device{named},
		Evidence: map[string][]model.Evidence{routerID: {
			evidenceAt(now, "raw"), {Source: model.SourceUPnP, ObservedAt: now.Add(-EvidenceRetention - time.Second)},
		}},
	})
	if stored() != 1 {
		t.Error("evidence that had already expired was stored")
	}
	now = now.Add(EvidenceRetention)
	if got := read(t, s.Evidence, routerID); len(got) != 1 {
		t.Errorf("after exactly the retention: %+v", got)
	}
	now = now.Add(time.Second)
	if got := read(t, s.Evidence, routerID); len(got) != 0 || stored() != 1 {
		t.Errorf("expired evidence is still served: %+v", got)
	}
	apply(t, s, model.Update{})
	if stored() != 0 {
		t.Error("expired evidence is still stored")
	}
	if name := deviceOf(t, s, routerID).Name; name != "Gateway" {
		t.Errorf("the fact went with its evidence: %q", name)
	}
}

// A listener hears one service at a time, so it does not replace what a sweep or
// inventory listed until that is old.
func TestListenerEvidenceDefersToAnInventory(t *testing.T) {
	const inventoried = "three services"
	at := func(offset time.Duration, tier model.Tier, text string) model.Evidence {
		item := evidenceAt(testNow.Add(offset), text)
		item.Tier = tier
		return item
	}
	tests := []struct {
		name          string
		first, second model.Evidence
		want          string
	}{
		{"a listener soon after", at(0, model.TierInventory, inventoried), at(time.Hour, model.TierListen, "one"), inventoried},
		{"a listener soon after a sweep", at(0, model.TierSweep, inventoried), at(time.Hour, model.TierListen, "one"), inventoried},
		{"a listener much later", at(0, model.TierInventory, inventoried), at(listenDeference, model.TierListen, "one"), "one"},
		{"an inventory after a listener", at(0, model.TierListen, "one"), at(time.Hour, model.TierInventory, inventoried), inventoried},
		{"a listener after a listener", at(0, model.TierListen, "one"), at(time.Hour, model.TierListen, "two"), "two"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s := openTest(t)
			for _, item := range []model.Evidence{test.first, test.second} {
				apply(t, s, model.Update{
					Devices: []model.Device{router()}, Evidence: map[string][]model.Evidence{routerID: {item}},
				})
			}
			stored := read(t, s.Evidence, routerID)
			if len(stored) != 1 || stored[0].Text != test.want {
				t.Errorf("evidence = %+v, want %q", stored, test.want)
			}
		})
	}
}
