package parse

import (
	"os"
	"strings"
	"sync"
)

const (
	// vendorFile comes with nmap. Each line is a prefix and a name.
	vendorFile = "/usr/share/nmap/nmap-mac-prefixes"
	// vendorPrefixLength is the number of hexadecimal digits that name a vendor.
	vendorPrefixLength = 6
)

var systemVendors = sync.OnceValue(func() map[string]string {
	data, err := os.ReadFile(vendorFile)
	if err != nil {
		return nil
	}
	return parseVendors(string(data))
})

// SystemVendor names the maker of an interface from the prefix list that nmap
// installs, which is read once. It is empty when the list or the prefix is
// missing.
func SystemVendor(mac string) string { return vendorOf(systemVendors(), mac) }

func parseVendors(text string) map[string]string {
	vendors := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		prefix, name, found := strings.Cut(line, " ")
		if !found || len(prefix) != vendorPrefixLength {
			continue
		}
		if _, exists := vendors[prefix]; !exists {
			vendors[prefix] = strings.TrimSpace(name)
		}
	}
	return vendors
}

func vendorOf(vendors map[string]string, mac string) string {
	digits := strings.ToUpper(strings.ReplaceAll(mac, ":", ""))
	if len(digits) < vendorPrefixLength {
		return ""
	}
	return vendors[digits[:vendorPrefixLength]]
}
