package generator

var serviceNames = map[string]string{
	"_googlecast._tcp":      "Google Cast",
	"_googlezone._tcp":      "Google Zone",
	"_googcrossdevice._tcp": "Google cross-device",
	"_meshcop._udp":         "Thread mesh",
	"_trel._udp":            "Thread relay",
	"_matter._tcp":          "Matter",
	"_eero._tcp":            "eero",
	"_eerogw._tcp":          "eero gateway",
	"_eero-ebid._tcp":       "eero ebid",
	"_hap._tcp":             "HomeKit accessory",
	"_airplay._tcp":         "AirPlay",
	"_raop._tcp":            "AirPlay audio",
	"_kdeconnect._udp":      "KDE Connect",
	"_smb._tcp":             "Samba",
	"_device-info._tcp":     "Device Info",
}

type serviceDefinition struct {
	identifier string
	title      string
	subtitle   string
}

var socketServices = map[int]serviceDefinition{
	22:    {"ssh", "SSH", "Remote shell"},
	137:   {"samba", "Samba", "SMB file sharing"},
	138:   {"samba", "Samba", "SMB file sharing"},
	139:   {"samba", "Samba", "SMB file sharing"},
	445:   {"samba", "Samba", "SMB file sharing"},
	631:   {"cups", "CUPS", "Local printing service"},
	1716:  {"kde-connect", "KDE Connect", "Device pairing"},
	3389:  {"xrdp", "xrdp", "Remote desktop"},
	5353:  {"avahi", "Avahi / mDNS", "Local service discovery"},
	6566:  {"sane", "SANE", "Network scanner service"},
	7359:  {"jellyfin", "Jellyfin", "Media server"},
	8096:  {"jellyfin", "Jellyfin", "Media server"},
	20241: {"cloudflared", "cloudflared", "Local tunnel process"},
}

var processServices = map[string]serviceDefinition{
	"arc":       {"arcanum", "Arcanum", "Local application service"},
	"kimi-code": {"kimi-code", "Kimi Code", "Local application listeners"},
}
