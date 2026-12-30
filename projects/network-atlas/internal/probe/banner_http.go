package probe

import (
	"bufio"
	"context"
	"html"
	"io"
	"net"
	"net/http/httputil"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"udit.ca/network-atlas/internal/model"
)

const (
	pageChunk = 4096
	titleEnd  = "</title"
)

var (
	titlePattern    = regexp.MustCompile(`(?is)<title(?:\s[^>]*)?>(.*?)` + titleEnd)
	titleEndPattern = regexp.MustCompile(`(?i)` + titleEnd)
)

// readHTTPBanner asks for the front page and reads its title and the Server
// header. It writes the request itself, as an http.Client could follow a
// redirect, use a proxy or open another connection.
func readHTTPBanner(_ context.Context, conn net.Conn, to netip.AddrPort) []bannerText {
	request := "GET / HTTP/1.1\r\nHost: " + to.String() +
		"\r\nUser-Agent: network-atlas\r\nAccept: text/html\r\nAccept-Encoding: identity\r\nConnection: close\r\n\r\n"
	if _, err := io.WriteString(conn, request); err != nil {
		return nil
	}
	reader := bufio.NewReader(conn)
	if !readStatus(reader) {
		return nil
	}
	server, chunked := readHeaders(reader)
	// The server was asked to hang up after the page, so its length is not
	// looked at.
	var body io.Reader = reader
	if chunked {
		body = httputil.NewChunkedReader(reader)
	}
	return []bannerText{
		{model.FieldHTTPTitle, httpTitleDetail, pageTitle(readPage(body))},
		{model.FieldHTTPServer, httpServerDetail, server},
	}
}

// readStatus reads the status line and reports whether it is one of HTTP.
func readStatus(reader *bufio.Reader) bool {
	line, err := reader.ReadString('\n')
	fields := strings.Fields(line)
	if err != nil || len(fields) < 2 || !strings.HasPrefix(fields[0], "HTTP/") || len(fields[1]) != 3 {
		return false
	}
	_, err = strconv.ParseUint(fields[1], 10, 16)
	return err == nil
}

// readHeaders reads up to the body. It returns the first Server header and
// whether the body is chunked. Devices send headers that http.ReadResponse
// refuses, so a line that makes no sense is passed over. The connection's cap
// bounds what is read.
func readHeaders(reader *bufio.Reader) (server string, chunked bool) {
	for {
		line, err := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		// A line that was cut short is not used.
		if err != nil || line == "" {
			return server, chunked
		}
		name, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		value = strings.TrimSpace(value)
		switch {
		case strings.EqualFold(name, "Server") && server == "":
			server = value
		case strings.EqualFold(name, "Transfer-Encoding"):
			chunked = strings.HasSuffix(strings.ToLower(value), "chunked")
		}
	}
}

// readPage reads until a title has ended, the body has or reading fails.
func readPage(body io.Reader) []byte {
	var page []byte
	chunk := make([]byte, pageChunk)
	// searched is how much of the page is known to hold no title, so that no
	// byte is matched again each time more arrives.
	searched := 0
	for {
		count, err := body.Read(chunk)
		// The end of the title may be split between two reads.
		from := max(searched, len(page)-len(titleEnd))
		page = append(page, chunk[:count]...)
		if err != nil {
			return page
		}
		ends := titleEndPattern.FindAllIndex(page[from:], -1)
		if ends == nil {
			continue
		}
		if titlePattern.Match(page[searched:]) {
			return page
		}
		// A script may hold the end of a title that was never opened.
		searched = from + ends[len(ends)-1][1]
	}
}

// pageTitle returns the title of a page on one line, or nothing. A title that
// is not UTF-8 is taken to be Latin-1.
func pageTitle(page []byte) string {
	match := titlePattern.FindSubmatch(page)
	if match == nil {
		return ""
	}
	title := string(match[1])
	if !utf8.ValidString(title) {
		title = latin1(match[1])
	}
	return strings.Join(strings.Fields(html.UnescapeString(title)), " ")
}

// latin1 decodes ISO 8859-1, in which each byte is the rune of its value.
func latin1(text []byte) string {
	runes := make([]rune, len(text))
	for index, value := range text {
		runes[index] = rune(value)
	}
	return string(runes)
}
