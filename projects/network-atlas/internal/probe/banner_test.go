package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// bannerFact is the part of a fact that differs between tests.
type bannerFact struct {
	port  int
	field model.Field
	value string
}

func bannerFacts(observations []model.Observation) []bannerFact {
	var result []bannerFact
	for _, seen := range observations {
		for _, fact := range seen.Facts {
			result = append(result, bannerFact{fact.Port, fact.Field, fact.Value})
		}
	}
	return result
}

func bannerTargets() model.ProbeTargets {
	return targetsOf([]model.Subnet{testSubnet()}, host(testHost, testMAC))
}

// bannerDials is what probing one host dials, in the order of attempts.
func bannerDials(address string) []string {
	var result []string
	for _, port := range []string{"22", "443", "80", "8080", "8443"} {
		result = append(result, "tcp4 "+address+":"+port)
	}
	return result
}

// probeBanners probes the test host and checks that each port was dialled once.
func probeBanners(t *testing.T, fake *fakeNet, banners *Banners) []model.Observation {
	t.Helper()
	got, err := banners.Probe(context.Background(), bannerTargets())
	if err != nil {
		t.Fatal(err)
	}
	if attempts := fake.attempts(); !slices.Equal(attempts, bannerDials(testHost)) {
		t.Errorf("dialled %v", attempts)
	}
	return got
}

func TestNewBanners(t *testing.T) {
	banners := NewBanners(model.TierInventory)
	if banners.Name() != "banner" || banners.tier != model.TierInventory {
		t.Errorf("name %q, tier %q", banners.Name(), banners.tier)
	}
	if banners.timeout != time.Second || banners.atOnce != bannersAtOnce || banners.dial == nil || banners.now == nil {
		t.Errorf("unexpected defaults: %+v", banners)
	}
}

func TestBannersReadEveryPort(t *testing.T) {
	fake := newFakeNet()
	bannerTCP(t, fake, 22, bannerSays(bannerSSH+"\r\n"))
	for port, secure := range map[uint16]bool{80: false, 443: true, 8080: false, 8443: true} {
		bannerWeb(t, fake, port, secure, serveBannerPage)
	}
	got := probeBanners(t, fake, testBanners(fake, patient))
	want := []bannerFact{
		{22, model.FieldSSHBanner, bannerSSH},
		{80, model.FieldHTTPTitle, bannerTitle},
		{80, model.FieldHTTPServer, bannerServer},
		{443, model.FieldTLSSubject, bannerSubject},
		{443, model.FieldHTTPTitle, bannerTitle},
		{443, model.FieldHTTPServer, bannerServer},
		{8080, model.FieldHTTPTitle, bannerTitle},
		{8080, model.FieldHTTPServer, bannerServer},
		{8443, model.FieldTLSSubject, bannerSubject},
		{8443, model.FieldHTTPTitle, bannerTitle},
		{8443, model.FieldHTTPServer, bannerServer},
	}
	if facts := bannerFacts(got); !slices.Equal(facts, want) {
		t.Errorf("got %v, want %v", facts, want)
	}
	if len(got) != 1 {
		t.Fatalf("got %d observations", len(got))
	}
	checkBannerObservation(t, got[0])
}

func checkBannerObservation(t *testing.T, seen model.Observation) {
	t.Helper()
	if seen.Source != model.SourceBanner || seen.Tier != model.TierSweep || seen.Reach != model.ReachAnswered ||
		!seen.ObservedAt.Equal(testTime) {
		t.Errorf("got %+v", seen)
	}
	if seen.MAC != testMAC || seen.Interface != testIface || !slices.Equal(seen.Addresses, []string{testHost}) {
		t.Errorf("device %q %q %v", seen.MAC, seen.Interface, seen.Addresses)
	}
	for _, fact := range seen.Facts {
		if fact.Source != model.SourceBanner || fact.Level != model.LevelStated || fact.Detail == "" ||
			!fact.ObservedAt.Equal(testTime) {
			t.Errorf("fact %+v", fact)
		}
	}
	if seen.Evidence == nil || seen.Evidence.Source != model.SourceBanner || seen.Evidence.Tier != model.TierSweep {
		t.Fatalf("evidence %+v", seen.Evidence)
	}
	for _, line := range []string{
		testHost + " port 22, SSH identification string: " + bannerSSH,
		testHost + " port 8443, TLS certificate subject: " + bannerSubject,
	} {
		if !strings.Contains(seen.Evidence.Text, line) {
			t.Errorf("%q is not in %q", line, seen.Evidence.Text)
		}
	}
}

func TestBannersStayInScope(t *testing.T) {
	unapproved := testSubnet()
	unapproved.Approved = false
	public := model.Subnet{CIDR: "203.0.113.0/24", Approved: true}
	cases := []struct {
		name    string
		targets model.ProbeTargets
	}{
		{"no subnets", targetsOf(nil, host(testHost, testMAC))},
		{"not approved", targetsOf([]model.Subnet{unapproved}, host(testHost, testMAC))},
		{"not private", targetsOf([]model.Subnet{public}, host("203.0.113.5", testMAC))},
		{"outside the subnet", targetsOf([]model.Subnet{testSubnet()}, host("192.168.51.10", testMAC))},
		{"loopback", targetsOf([]model.Subnet{testSubnet()}, host("127.0.0.1", testMAC))},
		{"broadcast address", targetsOf([]model.Subnet{testSubnet()}, host("192.168.50.255", testMAC))},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fake := newFakeNet()
			got, err := testBanners(fake, patient).Probe(context.Background(), test.targets)
			if err != nil || len(got) != 0 || len(fake.attempts()) != 0 {
				t.Errorf("got %+v, %v after dialling %v", got, err, fake.attempts())
			}
		})
	}
}

func TestBannersDialAHostListedTwiceOnce(t *testing.T) {
	fake := newFakeNet()
	got, err := testBanners(fake, patient).Probe(context.Background(), targetsOf([]model.Subnet{testSubnet()},
		host(testHost, ""), host(testHost, testMAC), host("192.168.51.10", "")))
	if err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v from closed ports", got, err)
	}
	if attempts := fake.attempts(); !slices.Equal(attempts, bannerDials(testHost)) {
		t.Errorf("dialled %v", attempts)
	}
}

func TestBannersDoNotFollowRedirects(t *testing.T) {
	var visits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { visits.Add(1) }))
	t.Cleanup(target.Close)
	fake := newFakeNet()
	for port, secure := range map[uint16]bool{80: false, 443: true} {
		bannerWeb(t, fake, port, secure, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Server", bannerServer)
			w.Header().Set("Location", target.URL)
			w.WriteHeader(http.StatusFound)
		})
	}
	got := probeBanners(t, fake, testBanners(fake, patient))
	want := []bannerFact{
		{80, model.FieldHTTPServer, bannerServer},
		{443, model.FieldTLSSubject, bannerSubject},
		{443, model.FieldHTTPServer, bannerServer},
	}
	if facts := bannerFacts(got); !slices.Equal(facts, want) {
		t.Errorf("got %v, want %v", facts, want)
	}
	if visits.Load() != 0 {
		t.Errorf("the redirect was followed %d times", visits.Load())
	}
}

func TestBannerRequests(t *testing.T) {
	sent := make(chan string, 1)
	fake := newFakeNet()
	bannerTCP(t, fake, 22, func(conn net.Conn) {
		_, _ = io.WriteString(conn, bannerSSH+"\r\n")
		received, _ := io.ReadAll(conn)
		sent <- string(received)
	})
	requests := make(chan *http.Request, 1)
	bannerWeb(t, fake, 8080, false, func(w http.ResponseWriter, r *http.Request) {
		requests <- r
		serveBannerPage(w, r)
	})
	probeBanners(t, fake, testBanners(fake, patient))
	if received := <-sent; received != "" {
		t.Errorf("sent %q to the SSH server", received)
	}
	request := <-requests
	if request.Method != http.MethodGet || request.URL.Path != "/" || request.Host != testHost+":8080" || !request.Close {
		t.Errorf("got %s %s for %s, close %v", request.Method, request.URL, request.Host, request.Close)
	}
	for _, name := range []string{"Authorization", "Cookie", "Upgrade"} {
		if request.Header.Get(name) != "" {
			t.Errorf("sent a %s header", name)
		}
	}
}

func TestBannerReplies(t *testing.T) {
	const ok = "HTTP/1.1 200 OK\r\n"
	title := func(value string) []bannerFact { return []bannerFact{{80, model.FieldHTTPTitle, value}} }
	ssh := func(value string) []bannerFact { return []bannerFact{{22, model.FieldSSHBanner, value}} }
	page := []bannerFact{{80, model.FieldHTTPTitle, "NAS"}, {80, model.FieldHTTPServer, bannerServer}}
	cases := []struct {
		name, says string
		port       uint16
		want       []bannerFact
	}{
		{"SSH after other lines", "Welcome\r\n\r\nSSH-2.0-dropbear\r\n", 22, ssh("SSH-2.0-dropbear")},
		{"SSH after a long line", strings.Repeat("a", 3*maxSSHLine) + "\nSSH-2.0-dropbear\n", 22,
			ssh("SSH-2.0-dropbear")},
		{"SSH prefix in the tail of a long line",
			strings.Repeat("a", maxSSHLine) + "SSH-1.0-tail\nSSH-2.0-dropbear\n", 22, ssh("SSH-2.0-dropbear")},
		{"SSH with control characters", "SSH-2.0-a\x00\x1b\xffb\n", 22, ssh("SSH-2.0-ab")},
		{"SSH too long for a fact", "SSH-2.0-" + strings.Repeat("a", 300) + "\n", 22,
			ssh("SSH-2.0-" + strings.Repeat("a", maxBannerText-len("SSH-2.0-")))},
		{"title over lines, with entities", ok + "\r\n<TITLE lang=en>\n Tom &amp;\n  Co </TITLE>", 80, title("Tom & Co")},
		{"title in Latin-1", ok + "\r\n<title>B\xfcro\x00</title>", 80, title("B\u00fcro")},
		{"title in UTF-8", ok + "\r\n<title>B\u00fcro</title>", 80, title("B\u00fcro")},
		{"header without a colon", ok + "junk\r\nServer: " + bannerServer + "\r\n\r\n<title>NAS</title>", 80, page},
		{"bad content length", ok + "Content-Length: many\r\nServer: " + bannerServer + "\r\n\r\n<title>NAS</title>",
			80, page},
		{"conflicting content lengths", ok + "Content-Length: 1\r\nContent-Length: 2\r\nSERVER:  " + bannerServer +
			" \r\n\r\n<title>NAS</title>", 80, page},
		{"bare newlines and a folded line", "HTTP/1.1 200 OK\nServer: " + bannerServer +
			"\n Server: folded\nServer: second\n\n<title>NAS</title>", 80, page},
		{"closing tag without a title", ok + "\r\n<script>\"</title>\"</script><title>NAS</title>", 80, title("NAS")},
		{"title in chunks", ok + "Transfer-Encoding: chunked\r\n\r\n9\r\n<title>ab\r\n4\r\nc</t\r\n5\r\nitle>\r\n", 80,
			title("abc")},
		{"title of an error page", "HTTP/1.0 401 Unauthorized\r\n\r\n<title>NAS</title>", 80, title("NAS")},
		{"other element", ok + "\r\n<titles>no</titles><title>yes</title>", 80, title("yes")},
		{"empty title", ok + "Server: \x1b\r\n\r\n<title> </title>", 80, nil},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fake := newFakeNet()
			bannerTCP(t, fake, test.port, bannerSays(test.says))
			got := probeBanners(t, fake, testBanners(fake, patient))
			if facts := bannerFacts(got); !slices.Equal(facts, test.want) {
				t.Errorf("got %v, want %v", facts, test.want)
			}
		})
	}
}

// A port that accepts a connection shows the host is there, whatever it says.
func TestBannersSurviveBadReplies(t *testing.T) {
	noise := strings.Repeat("\x00\xff\x16\x03", 64)
	for name, says := range map[string]string{
		"nothing": "", "noise": noise, "half a banner": "SSH-2.0-half", "half a header": "HTTP/1.1 200 OK\r\nServer: a",
		"bad status": "HTTP/1.1 abc\r\n\r\n", "alert": "\x15\x03\x01\x00\x02\x02\x28",
	} {
		t.Run(name, func(t *testing.T) {
			fake := newFakeNet()
			for _, port := range bannerPorts() {
				bannerTCP(t, fake, port.number, func(conn net.Conn) {
					_, _ = io.WriteString(conn, says)
					// The prober reads the end of the reply, so no test waits.
					_ = conn.(*net.TCPConn).CloseWrite()
					_, _ = io.Copy(io.Discard, conn)
				})
			}
			got := probeBanners(t, fake, testBanners(fake, patient))
			if len(got) != 1 || got[0].Reach != model.ReachAnswered || len(got[0].Facts) != 0 || got[0].Evidence != nil {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestBannerSubjectWhenTheServerWantsACertificate(t *testing.T) {
	for name, version := range map[string]uint16{"TLS 1.2": tls.VersionTLS12, "TLS 1.3": tls.VersionTLS13} {
		t.Run(name, func(t *testing.T) {
			fake := newFakeNet()
			bannerTLS(t, fake, serveBannerPage,
				&tls.Config{ClientAuth: tls.RequireAnyClientCert, MaxVersion: version})
			got := bannerFacts(probeBanners(t, fake, testBanners(fake, patient)))
			if want := []bannerFact{{443, model.FieldTLSSubject, bannerSubject}}; !slices.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

func TestBannersStopReadingAtTheCap(t *testing.T) {
	filler := strings.Repeat("a", 1000) + "\n"
	page := "HTTP/1.1 200 OK\r\nServer: " + bannerServer + "\r\n\r\n"
	server := []bannerFact{{80, model.FieldHTTPServer, bannerServer}}
	cases := []struct {
		name   string
		port   uint16
		handle func(net.Conn)
		want   []bannerFact
	}{
		{"SSH lines", 22, bannerFloods("", "not yet\n"), nil},
		{"headers", 80, bannerFloods("HTTP/1.1 200 OK\r\n", "A: "+filler), nil},
		{"body", 80, bannerFloods(page, filler), server},
		{"title without an end", 80, bannerFloods(page+"<title>", filler), server},
		{"title after the cap", 80,
			bannerFloods(page+strings.Repeat("a", maxBannerBytes), "<title>late</title>"), server},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fake := newFakeNet()
			bannerTCP(t, fake, test.port, test.handle)
			banners := testBanners(fake, patient)
			meter := meterBanners(banners)
			got := bannerFacts(probeBanners(t, fake, banners))
			if !slices.Equal(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
			if read := meter.read.Load(); read != maxBannerBytes {
				t.Errorf("read %d bytes, want %d", read, maxBannerBytes)
			}
		})
	}
}

// A device that offers only old versions or weak suites shows nothing over TLS.
func TestBannersRequireModernTLS(t *testing.T) {
	read := []bannerFact{
		{443, model.FieldTLSSubject, bannerSubject},
		{443, model.FieldHTTPTitle, bannerTitle},
		{443, model.FieldHTTPServer, bannerServer},
	}
	cases := []struct {
		name    string
		version uint16
		suites  []uint16
		want    []bannerFact
	}{
		{"only TLS 1.0", tls.VersionTLS10, nil, nil},
		{"only TLS 1.1", tls.VersionTLS11, nil, nil},
		{"TLS 1.2 with only an RSA key exchange", tls.VersionTLS12, []uint16{tls.TLS_RSA_WITH_AES_128_CBC_SHA}, nil},
		{"only TLS 1.2", tls.VersionTLS12, nil, read},
		{"only TLS 1.3", tls.VersionTLS13, nil, read},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fake := newFakeNet()
			bannerTLS(t, fake, serveBannerPage,
				&tls.Config{MinVersion: test.version, MaxVersion: test.version, CipherSuites: test.suites})
			got := bannerFacts(probeBanners(t, fake, testBanners(fake, patient)))
			if !slices.Equal(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestBannersStopReadingTLSAtTheCap(t *testing.T) {
	filler := []byte(strings.Repeat("a", 1000))
	fake := newFakeNet()
	bannerTLS(t, fake, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Server", bannerServer)
		for {
			if _, err := w.Write(filler); err != nil {
				return
			}
		}
	}, &tls.Config{})
	banners := testBanners(fake, patient)
	meter := meterBanners(banners)
	got := bannerFacts(probeBanners(t, fake, banners))
	want := []bannerFact{{443, model.FieldTLSSubject, bannerSubject}, {443, model.FieldHTTPServer, bannerServer}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if read := meter.read.Load(); read != maxBannerBytes {
		t.Errorf("read %d bytes, want %d", read, maxBannerBytes)
	}
}

// The title ends in a later chunk than a closing tag that opens nothing, and in
// an earlier one than the end of the page.
func TestReadPageStopsOnlyAfterATitle(t *testing.T) {
	cases := []struct {
		name   string
		chunks []string
		unread int
	}{
		{"closing tag in a script", []string{"<script></title></script>", "<title>NAS</title>", "rest"}, 1},
		{"split closing tags", []string{"</ti", "tle><TITLE>N", "AS</TI", "TLE>", "rest"}, 1},
		{"title opened after a closing tag", []string{"</title><title>", "NAS", "</title>", "rest"}, 1},
		{"other element", []string{"<titles></title>", "<title>NAS</title>"}, 0},
		{"bytes that are not UTF-8", []string{"\xff\xff\xff</title>", "<title>NAS", "</title>", "rest"}, 1},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			body := &chunkReader{chunks: test.chunks}
			if got := pageTitle(readPage(body)); got != "NAS" || len(body.chunks) != test.unread {
				t.Errorf("got %q with %d chunks unread, want %d", got, len(body.chunks), test.unread)
			}
		})
	}
}

func TestBannersStopAtTheEndOfTheTitle(t *testing.T) {
	fake := newFakeNet()
	// The server neither ends the page nor hangs up.
	bannerTCP(t, fake, 80, bannerSays("HTTP/1.1 200 OK\r\nContent-Length: 1000000\r\n\r\n"+bannerPage))
	// The time limit is too long to be what ends this probe.
	banners := testBanners(fake, bannerForever)
	got := bannerFacts(probeBanners(t, fake, banners))
	if want := []bannerFact{{80, model.FieldHTTPTitle, bannerTitle}}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Without the deadline these servers would keep the probe waiting forever.
func TestBannersGiveUpAtTheDeadline(t *testing.T) {
	fake := newFakeNet()
	for _, port := range bannerPorts() {
		bannerTCP(t, fake, port.number, bannerSays(""))
	}
	got := probeBanners(t, fake, testBanners(fake, brief))
	if facts := bannerFacts(got); len(facts) != 0 {
		t.Errorf("got %v from silent servers", facts)
	}
}

func TestBannerDeadlineCoversConnecting(t *testing.T) {
	banners := testBanners(newFakeNet(), brief)
	banners.dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	got, err := banners.Probe(context.Background(), bannerTargets())
	if err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestBannersStopWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake := newFakeNet()
	bannerTCP(t, fake, 22, bannerSays(bannerSSH+"\n"))
	bannerTCP(t, fake, 80, func(conn net.Conn) {
		cancel()
		_, _ = io.Copy(io.Discard, conn)
	})
	banners := testBanners(fake, bannerForever)
	banners.atOnce = 1
	got, err := banners.Probe(ctx, bannerTargets())
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v", err)
	}
	if facts := bannerFacts(got); !slices.Equal(facts, []bannerFact{{22, model.FieldSSHBanner, bannerSSH}}) {
		t.Errorf("got %v", facts)
	}
	want := []string{"tcp4 " + testHost + ":22", "tcp4 " + testHost + ":80"}
	if attempts := fake.attempts(); !slices.Equal(attempts, want) {
		t.Errorf("dialled %v, want %v", attempts, want)
	}
}

func TestBannersLimitOpenConnections(t *testing.T) {
	fake := newFakeNet()
	bannerTCP(t, fake, 22, bannerSays(bannerSSH+"\n"))
	bannerWeb(t, fake, 80, false, serveBannerPage)
	banners := testBanners(fake, patient)
	banners.atOnce = 2
	hosts := []model.ProbeHost{host(testHost, ""), host("192.168.50.11", ""), host("192.168.50.12", "")}
	got, err := banners.Probe(context.Background(), targetsOf([]model.Subnet{testSubnet()}, hosts...))
	if err != nil || len(got) != len(hosts) {
		t.Errorf("got %d observations, %v", len(got), err)
	}
	if fake.most > banners.atOnce || fake.open != 0 {
		t.Errorf("%d connections at once, %d left open", fake.most, fake.open)
	}
}
