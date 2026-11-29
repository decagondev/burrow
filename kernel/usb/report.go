// report.go reads a HID report descriptor (W40-S03, E40.F02) for the
// devices the boot protocol does not cover: gamepads and joysticks. It
// keeps the input fields of the device's application collection (each
// field's report id, bit offset and size, usage, logical range), and a
// Decoder turns each report into evdev events the way Linux's hid-input
// maps them: Generic Desktop X, Y, Z, Rx, Ry, Rz, slider, dial and wheel to
// ABS_*, the hat switch to ABS_HAT0X/HAT0Y, the D-pad usages to
// BTN_DPAD_*, buttons to BTN_GAMEPAD+n (or BTN_JOYSTICK+n, BTN_TRIGGER_HAPPY
// past 16). Usages it does not know are skipped, not refused (PIT-168):
// pads put vendor pages and padding in their reports. Pure.
// HID 1.11 §6.2.2; HID Usage Tables §4 (Generic Desktop), §12 (Button).
package usb

import "fmt"

// HID item tags (type and tag of the prefix byte, size bits masked).
const (
	itemInput      = 0x80
	itemCollection = 0xA0
	itemEndColl    = 0xC0
	itemUsagePage  = 0x04
	itemLogMin     = 0x14
	itemLogMax     = 0x24
	itemReportSize = 0x74
	itemReportID   = 0x84
	itemReportCnt  = 0x94
	itemPush       = 0xA4
	itemPop        = 0xB4
	itemUsage      = 0x08
	itemUsageMin   = 0x18
	itemUsageMax   = 0x28
	itemLong       = 0xFE

	pageDesktop = 0x01
	pageButton  = 0x09
	usageJoy    = 0x04
	usagePad    = 0x05
	usageMulti  = 0x08
	usageHat    = 0x39
	collApp     = 0x01
	flagConst   = 0x01
	flagVar     = 0x02
)

// Field is one input value of a report.
type Field struct {
	ReportID       uint8
	Bit, Size      int
	Page, Usage    uint16
	LogMin, LogMax int32
}

// Report is what a descriptor says: whether it is a gamepad (usage 5) or a
// joystick (4 or a multi-axis controller), and its input fields.
type Report struct {
	Application uint16
	Fields      []Field
	HasIDs      bool
}

type globals struct {
	page            uint16
	logMin, logMax  int32
	size, count, id int
}

// ParseReport reads a report descriptor; an error if it is not a gamepad's
// or a joystick's, or if it is malformed.
func ParseReport(d []byte) (Report, error) {
	var r Report
	var g globals
	var stack []globals
	var usages []uint32
	var umin, umax uint32
	depth, inApp := 0, false
	bits := map[uint8]int{}
	for i := 0; i < len(d); {
		pre := d[i]
		if pre == itemLong {
			if i+1 >= len(d) {
				return r, fmt.Errorf("hid: long item runs past the end")
			}
			i += 3 + int(d[i+1])
			continue
		}
		n := []int{0, 1, 2, 4}[pre&3]
		if i+1+n > len(d) {
			return r, fmt.Errorf("hid: item at %d runs past the end", i)
		}
		var u uint32
		for k := 0; k < n; k++ {
			u |= uint32(d[i+1+k]) << (8 * k)
		}
		s := signExtend(u, n)
		i += 1 + n
		switch pre &^ 3 {
		case itemUsagePage:
			g.page = uint16(u)
		case itemLogMin:
			g.logMin = s
		case itemLogMax:
			g.logMax = s
			if g.logMin >= 0 && s < 0 && n < 4 {
				g.logMax = int32(u) // an unsigned maximum (0..255 written as 1 byte)
			}
		case itemReportSize:
			g.size = int(u)
		case itemReportCnt:
			g.count = int(u)
		case itemReportID:
			g.id, r.HasIDs = int(u), true
		case itemPush:
			stack = append(stack, g)
		case itemPop:
			if len(stack) > 0 {
				g, stack = stack[len(stack)-1], stack[:len(stack)-1]
			}
		case itemUsage:
			if n < 4 {
				u |= uint32(g.page) << 16
			}
			usages = append(usages, u)
		case itemUsageMin:
			umin = u
		case itemUsageMax:
			umax = u
		case itemCollection:
			if depth == 0 && u == collApp && len(usages) > 0 {
				app := usages[0]
				if app>>16 == pageDesktop && (app&0xFFFF == usageJoy || app&0xFFFF == usagePad || app&0xFFFF == usageMulti) && r.Application == 0 {
					r.Application, inApp = uint16(app), true
				}
			}
			depth++
			usages, umin, umax = nil, 0, 0
		case itemEndColl:
			depth--
			if depth == 0 {
				inApp = false
			}
		case itemInput:
			for k := 0; k < g.count; k++ {
				if inApp && u&flagConst == 0 && u&flagVar != 0 {
					usage := uint32(0)
					switch {
					case k < len(usages):
						usage = usages[k]
					case len(usages) > 0:
						usage = usages[len(usages)-1]
					case umax >= umin && umax > 0 && umin+uint32(k) <= umax:
						usage = uint32(g.page)<<16 | (umin + uint32(k))
					}
					if usage != 0 {
						r.Fields = append(r.Fields, Field{ReportID: uint8(g.id), Bit: bits[uint8(g.id)], Size: g.size,
							Page: uint16(usage >> 16), Usage: uint16(usage), LogMin: g.logMin, LogMax: g.logMax})
					}
				}
				bits[uint8(g.id)] += g.size
			}
			usages, umin, umax = nil, 0, 0
		default:
			if pre&0x0C == 0x08 { // other local items
				break
			}
			if pre&0x0C == 0 { // output, feature: locals end
				usages, umin, umax = nil, 0, 0
			}
		}
	}
	if r.Application == 0 {
		return r, fmt.Errorf("hid: not a gamepad or a joystick")
	}
	return r, nil
}

func signExtend(u uint32, n int) int32 {
	switch n {
	case 1:
		return int32(int8(u))
	case 2:
		return int32(int16(u))
	}
	return int32(u)
}
