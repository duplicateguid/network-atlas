package parse

import (
	"regexp"
	"slices"
	"strings"

	"udit.ca/network-atlas/internal/model"
)

const (
	kindAudio = "audio"

	bluetoothController   = "Controller"
	bluetoothDevice       = "Device"
	bluetoothControllerID = "bt-controller"
)

var (
	usbPattern = regexp.MustCompile(`Bus (\d+) Device (\d+): ID ([0-9a-fA-F]{4}:[0-9a-fA-F]{4}) (.+)`)
	pciPattern = regexp.MustCompile(`^([0-9a-fA-F:.]+)\s+([^:]+):\s+(.+)`)

	bluetoothPattern     = regexp.MustCompile(`^\s*(Controller|Device) ([0-9A-Fa-f:]{17})\s*(.*)`)
	bluetoothNamePattern = regexp.MustCompile(`^\s*Name: (.+)`)

	// pciClasses are the classes worth listing, out of the many bridges and
	// system devices.
	pciClasses = []string{
		"ethernet controller", "non-volatile memory", "vga compatible", "audio device", "usb controller", "sata controller",
	}
)

// hardware is an observation of the parts of this machine that one tool lists.
func (c Capture) hardware(source string, parts []model.Peripheral, lines []string) []model.Observation {
	for index := range parts {
		parts[index].Source, parts[index].SourceFile = source, c.File
	}
	seen := c.local(source)
	seen.Peripherals = parts
	seen.Evidence = c.evidence(source, lines...)
	return []model.Observation{seen}
}

// eachLine collects what read makes of the lines of a text, with those lines.
func eachLine(text string, read func(line string) (model.Peripheral, bool)) (parts []model.Peripheral, lines []string) {
	for _, line := range strings.Split(text, "\n") {
		if part, ok := read(line); ok {
			parts = append(parts, part)
			lines = append(lines, line)
		}
	}
	return parts, lines
}

// USB reads `lsusb`, leaving out the root hubs.
func USB(text string, c Capture) []model.Observation {
	parts, lines := eachLine(text, usbDevice)
	return c.hardware(model.SourceUSB, parts, lines)
}

func usbDevice(line string) (model.Peripheral, bool) {
	match := usbPattern.FindStringSubmatch(line)
	if match == nil || containsAny(match[4], "root hub") {
		return model.Peripheral{}, false
	}
	bus, device, id, name := match[1], match[2], match[3], strings.TrimSpace(match[4])
	return model.Peripheral{
		ID: "usb-" + bus + "-" + device, Category: model.PeripheralUSB, Kind: usbKind(name), Name: name,
		Subtitle: "USB device" + listSeparator + id, Location: "Bus " + bus + listSeparator + "device " + device,
		Facts: map[string]string{"USB ID": id},
	}, true
}

func usbKind(name string) string {
	switch {
	case containsAny(name, "c920", "webcam"):
		return "camera"
	case containsAny(name, "keychron"):
		return "keyboard"
	case containsAny(name, "arctis", kindAudio, "headset"):
		return kindAudio
	default:
		return "usb"
	}
}

// PCI reads `lspci -nn`, leaving out the classes that are not in pciClasses.
func PCI(text string, c Capture) []model.Observation {
	parts, lines := eachLine(text, pciDevice)
	return c.hardware(model.SourcePCI, parts, lines)
}

func pciDevice(line string) (model.Peripheral, bool) {
	match := pciPattern.FindStringSubmatch(line)
	if match == nil || !containsAny(match[2], pciClasses...) {
		return model.Peripheral{}, false
	}
	location, class, name := match[1], strings.TrimSpace(match[2]), strings.TrimSpace(match[3])
	kind := "chip"
	if containsAny(class, kindAudio) {
		kind = kindAudio
	}
	return model.Peripheral{
		ID:       "pci-" + strings.NewReplacer(":", "-", ".", "-").Replace(location),
		Category: model.PeripheralInternal, Kind: kind, Name: name, Subtitle: class, Location: "PCI " + location,
		Facts: map[string]string{"Function": location, "Class": class},
	}, true
}

// Bluetooth reads `bluetoothctl show`, `bluetoothctl devices Paired` and
// `bluetoothctl devices Connected`. They share a source, so they are read
// together.
func Bluetooth(controller, paired, connected string, c Capture) []model.Observation {
	parts, lines := bluetoothControllers(controller)
	_, linked := eachLine(connected, bluetoothPeripheral)
	devices, deviceLines := eachLine(paired, bluetoothPeripheral)
	for index := range devices {
		state := "no"
		if slices.Contains(linked, deviceLines[index]) {
			state = "yes"
		}
		devices[index].Facts["Connected"] = state
	}
	return c.hardware(model.SourceBluetooth, append(parts, devices...), append(lines, deviceLines...))
}

// bluetoothControllers reads the one controller that `bluetoothctl show`
// describes, whose name is on a line of its own.
func bluetoothControllers(text string) (parts []model.Peripheral, lines []string) {
	for _, line := range strings.Split(text, "\n") {
		if match := bluetoothPattern.FindStringSubmatch(line); match != nil && match[1] == bluetoothController {
			if len(parts) > 0 {
				break
			}
			parts = append(parts, bluetoothPart(bluetoothControllerID, "controller", "Bluetooth controller", match[2]))
			lines = append(lines, line)
		} else if name := bluetoothNamePattern.FindStringSubmatch(line); name != nil && len(parts) > 0 {
			parts[0].Name = strings.TrimSpace(name[1])
			lines = append(lines, line)
		}
	}
	return parts, lines
}

func bluetoothPeripheral(line string) (model.Peripheral, bool) {
	match := bluetoothPattern.FindStringSubmatch(line)
	if match == nil || match[1] != bluetoothDevice {
		return model.Peripheral{}, false
	}
	address, name := strings.ToLower(match[2]), strings.TrimSpace(match[3])
	if name == "" {
		name = address
	}
	return bluetoothPart("bt-"+strings.ReplaceAll(address, ":", "-"), "device", name, address), true
}

func bluetoothPart(id, kind, name, address string) model.Peripheral {
	return model.Peripheral{
		ID: id, Category: model.PeripheralBluetooth, Kind: kind, Name: name, Subtitle: "Bluetooth " + kind,
		Facts: map[string]string{"Address": strings.ToLower(address)},
	}
}

// containsAny ignores the case of value. The candidates are lower case.
func containsAny(value string, candidates ...string) bool {
	value = strings.ToLower(value)
	return slices.ContainsFunc(candidates, func(candidate string) bool { return strings.Contains(value, candidate) })
}
