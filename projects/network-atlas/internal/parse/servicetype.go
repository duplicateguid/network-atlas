package parse

import (
	"strings"
	"unicode"
)

// serviceTypes gives the service type behind each name that avahi-browse shows
// in its place, unless it runs with --no-db-lookup. The names are those of the
// service type database of avahi 0.8.
var serviceTypes = map[string]string{
	"ACCES I/O Products eNET- Server":             "_aioenet._tcp",
	"Adobe Acrobat":                               "_acrobatSRV._tcp",
	"Adobe Version Cue":                           "_adobe-vc._tcp",
	"AirPlay Remote Video":                        "_airplay._tcp",
	"AirTunes Remote Audio":                       "_raop._tcp",
	"Amazon Fire TV":                              "_amzn-wplay._tcp",
	"Apple AirPort":                               "_airport._tcp",
	"Apple File Sharing":                          "_afpovertcp._tcp",
	"Apple Home Sharing":                          "_home-sharing._tcp",
	"Apple Net Assistant":                         "_net-assistant._udp",
	"Apple TimeMachine":                           "_adisk._tcp",
	"APT Package Repository":                      "_apt._tcp",
	"Asterisk Exchange":                           "_iax._udp",
	"Bazaar":                                      "_bzr._tcp",
	"Device Info":                                 "_device-info._tcp",
	"Digital Photo Sharing":                       "_dpap._tcp",
	"Distributed Compiler":                        "_distcc._tcp",
	"DNS Server":                                  "_domain._udp",
	"DVD or CD Sharing":                           "_odisk._tcp",
	"FTP File Transfer":                           "_ftp._tcp",
	"GnuPG/PGP HKP Key Server":                    "_pgpkey-hkp._tcp",
	"Gobby Collaborative Editor Session":          "_lobby._tcp",
	"H.323 Telephony":                             "_h323._tcp",
	"iChat Presence":                              "_presence._tcp",
	"IMAP Mail Access":                            "_imap._tcp",
	"Internet Printer":                            "_ipp._tcp",
	"iPod Touch Music Library":                    "_touch-able._tcp",
	"iTunes Audio Access":                         "_daap._tcp",
	"iTunes Remote Control":                       "_dacp._tcp",
	"KDE System Guard":                            "_ksysguard._tcp",
	"LDAP Directory Server":                       "_ldap._tcp",
	"MacOS X Duplicate Machine Suppression":       "_MacOSXDupSuppress._tcp",
	"Microsoft Windows Network":                   "_smb._tcp",
	"Mumble Server":                               "_mumble._tcp",
	"Music Player Daemon":                         "_mpd._tcp",
	"Network File System":                         "_nfs._tcp",
	"NTP Time Server":                             "_ntp._udp",
	"OLPC Presence":                               "_presence_olpc._tcp",
	"OmniWeb Bookmark Sharing":                    "_omni-bookmark._tcp",
	"PDL Printer":                                 "_pdl-datastream._tcp",
	"POP3 Mail Access":                            "_pop3._tcp",
	"PostgreSQL Server":                           "_postgresql._tcp",
	"PulseAudio Sound Server":                     "_pulse-server._tcp",
	"PulseAudio Sound Sink":                       "_pulse-sink._tcp",
	"PulseAudio Sound Source":                     "_pulse-source._tcp",
	"QNAP NAS":                                    "_qdiscover._tcp",
	"RealPlayer Shared Favorites":                 "_realplayfavs._tcp",
	"Remote Disk Management":                      "_udisks-ssh._tcp",
	"Remote Jukebox":                              "_remote-jukebox._tcp",
	"RTP Realtime Streaming Server":               "_rtp._udp",
	"RTSP Realtime Streaming Server":              "_rtsp._tcp",
	"Secure Internet Printer":                     "_ipps._tcp",
	"Secure WebDAV File Share":                    "_webdavs._tcp",
	"Secure Web Site":                             "_https._tcp",
	"SFTP File Transfer":                          "_sftp-ssh._tcp",
	"SIP Telephony":                               "_sip._udp",
	"Skype VoIP":                                  "_skype._tcp",
	"SSH Remote Terminal":                         "_ssh._tcp",
	"SubEthaEdit Collaborative Text Editor":       "_see._tcp",
	"Subversion Revision Control":                 "_svn._tcp",
	"Telnet Remote Terminal":                      "_telnet._tcp",
	"TFTP Trivial File Transfer":                  "_tftp._udp",
	"Thousand Parsec Server (HTTP Tunnel)":        "_tp-http._tcp",
	"Thousand Parsec Server (Secure HTTP Tunnel)": "_tp-https._tcp",
	"Thousand Parsec Server (Secure)":             "_tps._tcp",
	"Thousand Parsec Server":                      "_tp._tcp",
	"Timbuktu Remote Desktop Control":             "_timbuktu._tcp",
	"UNIX Printer":                                "_printer._tcp",
	"Virtual Machine Manager":                     "_libvirt._tcp",
	"VLC Streaming":                               "_vlc-http._tcp",
	"VNC Remote Access":                           "_rfb._tcp",
	"WebDAV File Share":                           "_webdav._tcp",
	"Web Site":                                    "_http._tcp",
	"Web Syndication RSS":                         "_rss._tcp",
	"Window Shifter":                              "_shifter._tcp",
	"Workstation":                                 "_workstation._tcp",
	"Xpra Session Server":                         "_xpra._tcp",
}

// serviceType returns the service type that a name stands for, or the name when
// it is not a known one.
func serviceType(name string) string {
	if known, found := serviceTypes[name]; found {
		return known
	}
	return name
}

// splitServiceType splits an instance from the service type after it. A type
// shown by its name may hold spaces, as the instance may.
func splitServiceType(text string) (instance, kind string) {
	split := strings.LastIndexFunc(text, unicode.IsSpace)
	if protocolOf(text[split+1:]) == "" {
		split = displayedTypeStart(text, split)
	}
	return strings.TrimSpace(text[:max(split, 0)]), serviceType(text[split+1:])
}

// displayedTypeStart finds the space before the longest known name that ends
// the text, or returns fallback.
func displayedTypeStart(text string, fallback int) int {
	longest := 0
	for name := range serviceTypes {
		if len(name) > longest && strings.HasSuffix(text, " "+name) {
			longest = len(name)
		}
	}
	if longest == 0 {
		return fallback
	}
	return len(text) - longest - 1
}

// protocolOf returns the transport protocol of a service type, or nothing when
// the text is not one.
func protocolOf(kind string) string {
	switch {
	case !strings.HasPrefix(kind, "_"):
		return ""
	case strings.HasSuffix(kind, "._"+protocolTCP):
		return protocolTCP
	case strings.HasSuffix(kind, "._"+protocolUDP):
		return protocolUDP
	default:
		return ""
	}
}
