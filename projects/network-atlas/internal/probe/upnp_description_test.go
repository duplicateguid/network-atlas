package probe

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestUPnPReplyGivesAPlainLocationOnTheResponder(t *testing.T) {
	const good = "http://127.0.0.1:80/d.xml?id=1"
	tests := map[string]struct {
		reply string
		want  string
	}{
		"plain":              {upnpReply(good), good},
		"no empty line":      {"HTTP/1.1 200 OK\r\nLocation: " + good, good},
		"no location":        {"HTTP/1.1 200 OK\r\n\r\n", ""},
		"an announcement":    {"NOTIFY * HTTP/1.1\r\nLOCATION: " + good + "\r\n\r\n", ""},
		"an error":           {"HTTP/1.1 404 Not Found\r\nLOCATION: " + good + "\r\n\r\n", ""},
		"another scheme":     {upnpReply("https://127.0.0.1/"), ""},
		"a file":             {upnpReply("file:///etc/passwd"), ""},
		"a user":             {upnpReply("http://user:word@127.0.0.1/"), ""},
		"a name":             {upnpReply("http://localhost/"), ""},
		"a neighbour":        {upnpReply("http://127.0.0.2/"), ""},
		"an address outside": {upnpReply("http://192.0.2.1/"), ""},
		"another spelling":   {upnpReply("http://2130706433/"), ""},
		"mapped into IPv6":   {upnpReply("http://[::ffff:127.0.0.1]/"), ""},
		"port zero":          {upnpReply("http://127.0.0.1:0/"), ""},
		"port too high":      {upnpReply("http://127.0.0.1:65536/"), ""},
		"not a URL":          {upnpReply("http://127.0.0.1:port/%zz"), ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got, ok := parseUPnPReply([]byte(test.reply), upnpLoopback)
			if got.url != test.want || ok != (test.want != "") {
				t.Errorf("parseUPnPReply() = %+v, %t; want %q", got, ok, test.want)
			}
		})
	}
}

func TestUPnPFetchLimits(t *testing.T) {
	padded := func(size int) string { return upnpTestXML + strings.Repeat(" ", size-len(upnpTestXML)) }
	tests := map[string]struct {
		status  int
		text    string
		wantErr error
		ok      bool
	}{
		"the largest":    {http.StatusOK, padded(upnpMaxDescription), nil, true},
		"too large":      {http.StatusOK, padded(upnpMaxDescription + 1), errUPnPSize, false},
		"not found":      {http.StatusNotFound, upnpTestXML, errUPnPStatus, false},
		"empty":          {http.StatusOK, "", nil, false},
		"cut off":        {http.StatusOK, upnpTestXML[:200], nil, false},
		"another format": {http.StatusOK, "<html><body>Sign in</body></html>", nil, false},
		"an entity": {http.StatusOK, `<!DOCTYPE root [<!ENTITY x SYSTEM "file:///etc/passwd">]>` +
			`<root><device><friendlyName>&x;</friendlyName></device></root>`, nil, false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			server, host := upnpServe(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.text))
			})
			_, err := upnpTestProber(nil).fetch(t.Context(), upnpTestLink, upnpLocation{server.URL, host})
			if (err == nil) != test.ok || (test.wantErr != nil && !errors.Is(err, test.wantErr)) {
				t.Errorf("fetch() = %v, want success %t, %v", err, test.ok, test.wantErr)
			}
		})
	}
	t.Run("a bad URL", func(t *testing.T) {
		if _, err := upnpTestProber(nil).fetch(t.Context(), upnpTestLink, upnpLocation{url: ":"}); err == nil {
			t.Error("fetch() succeeded")
		}
	})
	t.Run("a dropped connection", func(t *testing.T) {
		server, host := upnpServe(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte(upnpTestXML[:100]))
		})
		if _, err := upnpTestProber(nil).fetch(t.Context(), upnpTestLink, upnpLocation{server.URL, host}); err == nil {
			t.Error("fetch() succeeded")
		}
	})
}

func TestUPnPFetchGivesUpOnASlowDevice(t *testing.T) {
	for name, begin := range map[string]func(w http.ResponseWriter){
		"no answer": func(http.ResponseWriter) {},
		"half an answer": func(w http.ResponseWriter) {
			_, _ = w.Write([]byte(upnpTestXML[:100]))
			_ = http.NewResponseController(w).Flush()
		},
	} {
		t.Run(name, func(t *testing.T) {
			server, _ := upnpServe(t, func(w http.ResponseWriter, r *http.Request) {
				begin(w)
				<-r.Context().Done()
			})
			p := upnpTestProber(&upnpFakeConn{datagrams: []upnpDatagram{{upnpLoopback, upnpReply(server.URL)}}})
			p.fetchDeadline = 50 * time.Millisecond
			// A device that is slow is not an error.
			if seen, err := p.Probe(t.Context(), upnpTargets(upnpTestCIDR)); err != nil || len(seen) != 0 {
				t.Errorf("Probe() = %v, %v", seen, err)
			}
		})
	}
}

func TestUPnPFollowsNoRedirect(t *testing.T) {
	var followed atomic.Int32
	target, _ := upnpServe(t, func(w http.ResponseWriter, _ *http.Request) {
		followed.Add(1)
		_, _ = w.Write([]byte(upnpTestXML))
	})
	server, host := upnpServe(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, target.URL, http.StatusFound)
			return
		}
		if r.URL.Path == "/here" {
			http.Redirect(w, r, "/followed", http.StatusFound)
			return
		}
		followed.Add(1)
	})
	for _, path := range []string{"/away", "/here"} {
		_, err := upnpTestProber(nil).fetch(t.Context(), upnpTestLink, upnpLocation{server.URL + path, host})
		if !errors.Is(err, errUPnPStatus) {
			t.Errorf("fetch(%s) = %v", path, err)
		}
	}
	if followed.Load() != 0 {
		t.Errorf("followed %d redirects", followed.Load())
	}
}

// The client itself refuses other addresses, whatever its request says.
func TestUPnPClientConnectsOnlyToItsHost(t *testing.T) {
	var reached atomic.Int32
	server, host := upnpServe(t, func(http.ResponseWriter, *http.Request) { reached.Add(1) })
	elsewhere := upnpLink{scope: scope{prefix: netip.MustParsePrefix("127.0.0.8/29")}, source: upnpLoopback}
	for name, client := range map[string]*http.Client{
		"another host":   upnpClient(upnpTestLink, netip.AddrPortFrom(upnpNeighbour, host.Port())),
		"another port":   upnpClient(upnpTestLink, netip.AddrPortFrom(host.Addr(), 1)),
		"another subnet": upnpClient(elsewhere, host),
	} {
		response, err := client.Get(server.URL)
		if err == nil {
			_ = response.Body.Close()
		}
		if !errors.Is(err, errUPnPAddress) {
			t.Errorf("%s: Get() = %v", name, err)
		}
		if client.Transport.(*http.Transport).Proxy != nil {
			t.Errorf("%s: uses a proxy", name)
		}
	}
	if reached.Load() != 0 {
		t.Errorf("reached the server %d times", reached.Load())
	}
	if err := checkUPnPAddress(upnpTestLink.scope, host, "nonsense"); err == nil {
		t.Error("an address that does not parse is accepted")
	}
}

// Every handler is held until the limit is reached, so that the limit is also
// what is running at once. A fetch that the limit allows is never early enough
// to fail this; the pause only gives one that it should stop time to arrive.
func TestUPnPFetchesSixteenAtATime(t *testing.T) {
	const limit, pause, patience = 16, 500 * time.Millisecond, time.Minute
	var running, most atomic.Int32
	release := make(chan struct{})
	arrived := make(chan struct{}, 3*limit)
	server, host := upnpServe(t, func(w http.ResponseWriter, _ *http.Request) {
		now := running.Add(1)
		for held := most.Load(); now > held && !most.CompareAndSwap(held, now); held = most.Load() {
		}
		arrived <- struct{}{}
		<-release
		running.Add(-1) // before the answer, which lets the next one start
		_, _ = w.Write([]byte(upnpTestXML))
	})
	locations := make([]upnpLocation, 3*limit)
	for index := range locations {
		locations[index] = upnpLocation{fmt.Sprintf("%s/%d", server.URL, index), host}
	}
	done := make(chan []model.Observation)
	go func() {
		done <- upnpTestProber(nil).describe(t.Context(), upnpTestLink, locations, time.Now())
	}()
	for range limit {
		select {
		case <-arrived:
		case <-time.After(patience):
			t.Errorf("only %d fetches at once", most.Load())
			close(release)
			<-done
			return
		}
	}
	select {
	case <-arrived:
	case <-time.After(pause):
	}
	close(release)
	seen := <-done
	if most.Load() != limit {
		t.Errorf("%d fetches at once, want %d", most.Load(), limit)
	}
	if len(seen) != 1 || strings.Count(seen[0].Evidence.Text, "location: ") != len(locations) {
		t.Errorf("described %+v", seen)
	}
}

func TestUPnPFetchRefusesALongHeader(t *testing.T) {
	server, host := upnpServe(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Padding", strings.Repeat("x", 32<<10))
		_, _ = w.Write([]byte(upnpTestXML))
	})
	if _, err := upnpTestProber(nil).fetch(t.Context(), upnpTestLink, upnpLocation{server.URL, host}); err == nil {
		t.Error("fetch() succeeded")
	}
}

func TestUPnPFetchConnectsFromItsSourceForOneRequest(t *testing.T) {
	var from netip.Addr
	var closes bool
	server, host := upnpServe(t, func(w http.ResponseWriter, r *http.Request) {
		if remote, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
			from = remote.Addr()
		}
		closes = r.Close
		_, _ = w.Write([]byte(upnpTestXML))
	})
	link := upnpTestLink
	link.source = upnpNeighbour
	if _, err := upnpTestProber(nil).fetch(t.Context(), link, upnpLocation{server.URL, host}); err != nil {
		t.Fatal(err)
	}
	if from != upnpNeighbour || !closes {
		t.Errorf("connected from %s, closing %t", from, closes)
	}
}

func upnpDeviceXML(deviceType, name string) string {
	return "<root><device><deviceType>urn:schemas-upnp-org:device:" + deviceType +
		"</deviceType><friendlyName>" + name + "</friendlyName></device></root>"
}

// upnpProbeOnce probes one device that answers with the locations.
func upnpProbeOnce(t *testing.T, locations ...string) []model.Observation {
	t.Helper()
	conn := &upnpFakeConn{}
	for _, location := range locations {
		conn.datagrams = append(conn.datagrams, upnpDatagram{upnpLoopback, upnpReply(location)})
	}
	seen, err := upnpTestProber(conn).Probe(t.Context(), upnpTargets(upnpTestCIDR))
	if err != nil {
		t.Fatal(err)
	}
	return seen
}

// upnpStatedFacts is the facts without what differs from one probe to the next.
func upnpStatedFacts(t *testing.T, seen []model.Observation) []model.Fact {
	t.Helper()
	if len(seen) != 1 {
		t.Fatalf("got %d observations, want 1", len(seen))
	}
	facts := slices.Clone(seen[0].Facts)
	for index := range facts {
		facts[index].ObservedAt = time.Time{}
	}
	return facts
}

// The paths and names sort the generic device first, which its type outranks.
func upnpServeTwoDevices(t *testing.T) (generic, printer string) {
	t.Helper()
	serve := func() string {
		server, _ := upnpServe(t, func(w http.ResponseWriter, r *http.Request) {
			text := upnpDeviceXML("Printer:1", "Printer")
			if r.URL.Path == "/basic" {
				text = upnpDeviceXML("Basic:1", "Appliance")
			}
			_, _ = w.Write([]byte(text))
		})
		return server.URL
	}
	return serve(), serve()
}

func TestUPnPStatesOneDescriptionForAnAddress(t *testing.T) {
	one, other := upnpServeTwoDevices(t)
	tests := map[string][]string{
		"one port":   {one + "/basic", one + "/printer"},
		"two ports":  {one + "/basic", other + "/printer"},
		"other port": {other + "/basic", one + "/printer"},
	}
	want := map[model.Field]string{
		model.FieldName: "Printer", model.FieldUPnPType: "urn:schemas-upnp-org:device:Printer:1",
	}
	var first []model.Fact
	for name, locations := range tests {
		t.Run(name, func(t *testing.T) {
			for _, order := range [][]string{locations, {locations[1], locations[0]}} {
				seen := upnpProbeOnce(t, order...)
				facts := upnpStatedFacts(t, seen)
				if !reflect.DeepEqual(upnpFacts(seen[0]), want) || len(facts) != len(want) {
					t.Errorf("facts = %+v", facts)
				}
				if first == nil {
					first = facts
				}
				// A device that changes its port states the same facts.
				if !reflect.DeepEqual(facts, first) || slices.ContainsFunc(facts, func(f model.Fact) bool { return f.Port != 0 }) {
					t.Errorf("facts = %+v, want %+v", facts, first)
				}
				if !strings.Contains(seen[0].Evidence.Text, "friendlyName: Appliance") {
					t.Errorf("evidence = %q", seen[0].Evidence.Text)
				}
			}
		})
	}
}

func TestUPnPDescriptionsOfAnAddressHaveOneOrder(t *testing.T) {
	said := func(port uint16, path, deviceType, name, manufacturer, modelName string) upnpDescribed {
		location := upnpLocation{
			fmt.Sprintf("http://127.0.0.1:%d%s", port, path), netip.AddrPortFrom(upnpLoopback, port),
		}
		var description upnpDescription
		description.Device.Type, description.Device.Name = deviceType, name
		description.Device.Manufacturer, description.Device.Model = manufacturer, modelName
		result, _ := description.described(location)
		return result
	}
	const printer, renderer = "a:device:Printer:1", "a:device:MediaRenderer:1"
	// Each tells more than the one after it.
	tests := map[string][2]upnpDescribed{
		"over Basic":        {said(2, "/z", "z:device:Printer:1", "z", "", ""), said(1, "/a", "a:device:Basic:1", "a", "", "")},
		"over WFADevice":    {said(2, "/z", "z:device:Printer:1", "z", "", ""), said(1, "/a", "a:device:WFADevice:1", "a", "", "")},
		"generic over none": {said(2, "/z", "z:device:Basic:1", "z", "", ""), said(1, "/a", "", "a", "", "")},
		"by type":           {said(2, "/z", renderer, "z", "", ""), said(1, "/a", printer, "a", "", "")},
		"by name":           {said(2, "/z", printer, "a", "", ""), said(1, "/a", printer, "b", "", "")},
		"by path":           {said(2, "/a", printer, "a", "", ""), said(1, "/b", printer, "a", "", "")},
		"by manufacturer":   {said(2, "/a", printer, "a", "a", ""), said(1, "/a", printer, "a", "b", "")},
		"by model":          {said(2, "/a", printer, "a", "a", "a"), said(1, "/a", printer, "a", "a", "b")},
		"by location":       {said(1, "/a", printer, "a", "", ""), said(2, "/a", printer, "a", "", "")},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if upnpOrder(test[0], test[1]) >= 0 || upnpOrder(test[1], test[0]) <= 0 {
				t.Errorf("%+v does not come before %+v", test[0], test[1])
			}
		})
	}
}

func TestUPnPObservationsOfASubnetShareOneTime(t *testing.T) {
	answer := func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(upnpTestXML)) }
	one, _ := upnpServe(t, answer)
	two, _ := upnpServeAt(t, upnpNeighbour, answer)
	conn := &upnpFakeConn{datagrams: []upnpDatagram{
		{upnpNeighbour, upnpReply(two.URL)}, {upnpLoopback, upnpReply(one.URL)},
	}}
	seen, err := upnpTestProber(conn).Probe(t.Context(), upnpTargets(upnpTestCIDR))
	if err != nil || len(seen) != 2 {
		t.Fatalf("Probe() = %v, %v", seen, err)
	}
	at := seen[0].ObservedAt
	for _, observation := range seen {
		times := []time.Time{observation.ObservedAt, observation.Evidence.ObservedAt}
		for _, fact := range observation.Facts {
			times = append(times, fact.ObservedAt)
		}
		if slices.ContainsFunc(times, func(other time.Time) bool { return !other.Equal(at) }) {
			t.Errorf("observed at %v, want %s", times, at)
		}
	}
	if seen[0].Addresses[0] != upnpLoopback.String() || seen[1].Addresses[0] != upnpNeighbour.String() {
		t.Errorf("addresses %v, %v", seen[0].Addresses, seen[1].Addresses)
	}
}

func TestUPnPFetchReadsDeclaredEncodings(t *testing.T) {
	document := func(encoding, name string) string {
		return `<?xml version="1.0" encoding="` + encoding + `"?>` +
			`<root><device><friendlyName>` + name + `</friendlyName></device></root>`
	}
	tests := map[string]struct {
		text, want string
	}{
		"Latin-1":          {document("ISO-8859-1", "Caf\xe9"), "Caf\u00e9"},
		"lower case":       {document("iso-8859-1", "Caf\xe9"), "Caf\u00e9"},
		"ASCII":            {document("us-ascii", "Cafe"), "Cafe"},
		"UTF-8":            {document("UTF-8", "Caf\u00e9"), "Caf\u00e9"},
		"unknown":          {document("EBCDIC", "Cafe"), ""},
		"a bare ampersand": {document("ISO-8859-1", "Hall & Study"), ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			server, host := upnpServeText(t, test.text)
			got, err := upnpTestProber(nil).fetch(t.Context(), upnpTestLink, upnpLocation{server.URL, host})
			if got.Device.Name != test.want || (err == nil) != (test.want != "") {
				t.Errorf("fetch() = %q, %v; want %q", got.Device.Name, err, test.want)
			}
		})
	}
	t.Run("a read that fails", func(t *testing.T) {
		if _, err := upnpCharsetReader("us-ascii", iotest.ErrReader(errUPnPTest)); !errors.Is(err, errUPnPTest) {
			t.Errorf("upnpCharsetReader() = %v", err)
		}
	})
}

func TestUPnPLeavesOutWhatIsEmpty(t *testing.T) {
	location := upnpLocation{"http://127.0.0.1/", netip.AddrPortFrom(upnpLoopback, upnpDefaultPort)}
	var description upnpDescription
	description.Device.Name = " \x00\n"
	if said, ok := description.described(location); ok {
		t.Errorf("described() = %+v", said)
	}
	description.Device.Type = upnpTestType
	said, ok := description.described(location)
	seen := upnpObservations(upnpTestInterface, []upnpDescribed{said}, model.TierSweep, time.Now())
	if !ok || len(seen) != 1 || len(seen[0].Facts) != 1 || upnpFacts(seen[0])[model.FieldUPnPType] != upnpTestType {
		t.Errorf("observations = %+v", seen)
	}
}

func TestCleanUPnPText(t *testing.T) {
	for text, want := range map[string]string{
		"  Hall\r\n\tPrinter ":                    "Hall Printer",
		"red\x1b[31m\u0085\u009b":                 "red[31m",
		"abc\u202edef\u2066":                      "abcdef",
		"bad\xff byte":                            "bad byte",
		strings.Repeat("é", upnpMaxText):          strings.Repeat("é", upnpMaxText/2),
		strings.Repeat("a", upnpMaxText-1) + " b": strings.Repeat("a", upnpMaxText-1),
	} {
		if got := cleanUPnPText(text); got != want {
			t.Errorf("cleanUPnPText(%q) = %q, want %q", text, got, want)
		}
	}
}

// A device may answer with several root devices. The one that says the most is
// stated also when it answers after as many generic ones as are read.
func TestUPnPStatesTheBestOfTheLastReplyThatIsRead(t *testing.T) {
	one, other := upnpServeTwoDevices(t)
	var locations []string
	for index := range upnpMaxPerAddress - 1 {
		locations = append(locations, fmt.Sprintf("%s/basic?reply=%d", one, index))
	}
	facts := upnpStatedFacts(t, upnpProbeOnce(t, append(locations, other+"/printer")...))
	index := slices.IndexFunc(facts, func(fact model.Fact) bool { return fact.Field == model.FieldName })
	if index < 0 || facts[index].Value != "Printer" {
		t.Errorf("facts = %+v", facts)
	}
}
