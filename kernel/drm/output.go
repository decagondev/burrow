package drm

// output.go - what a driver's screen is, and what it is asked to show. One
// output is one row of Linux's objects: a CRTC (the picture's timing), a
// primary plane, a cursor plane if it has one, an encoder and a connector.

import (
	"fmt"
	"time"
)

// Monitor is what is plugged into an output.
type Monitor struct {
	Connected bool
	Mm        [2]uint32 // its size, 0 when it does not say
	Modes     []ModeInfo
	EDID      []byte
}

// Output is a driver's screen.
type Output interface {
	Kind() (connector, encoder uint32) // ModeConnector..., ModeEncoder...
	Monitor() Monitor
	Formats() (primary, cursor []uint32) // no cursor formats: no cursor plane
	ModeOK(m *ModeInfo) bool
	// Show makes f what is seen. Calls never overlap.
	Show(f Frame) error
	// Release goes back to the picture the firmware set, for the console.
	Release()
}

// Beat is an Output that knows its screen's pictures: when the last one
// began and how long each takes, and whether what Show was last told is
// what the screen reads.
type Beat interface {
	Beat() (last, period time.Duration)
	Seen() bool
}

// Rect is a part of a picture, in pixels.
type Rect struct{ X, Y, W, H int }

// Within is the part of r inside o; false when there is none.
func (r Rect) Within(o Rect) (Rect, bool) {
	x1, y1 := max(r.X, o.X), max(r.Y, o.Y)
	x2, y2 := min(r.X+r.W, o.X+o.W), min(r.Y+r.H, o.Y+o.H)
	return Rect{x1, y1, x2 - x1, y2 - y1}, x2 > x1 && y2 > y1
}

// Frame is a picture and its cursor.
type Frame struct {
	On    bool // false: a dark screen, and nothing below counts
	Mode  ModeInfo
	FB    *Framebuffer // nil: black
	Src   Rect         // the part of FB shown, as big as the mode
	Fresh bool         // FB, Src or FB's pixels changed
	Dirty []Rect       // ...only there; nil: anywhere

	Cursor      *Framebuffer // nil: none
	CursorX     int          // its top left corner on the screen
	CursorY     int
	HotX, HotY  int
	CursorFresh bool // its picture changed, not only its place
}

// NewMode is w x h at hz pictures a second with a reduced blanking.
func NewMode(w, h, hz int, preferred bool) ModeInfo {
	const (
		hBlank, hFront, hSync = 160, 48, 32
		vFront, vSync, vBack  = 3, 5, 23
	)
	m := ModeInfo{
		Hdisplay: uint16(w), Hsync_start: uint16(w + hFront), Hsync_end: uint16(w + hFront + hSync), Htotal: uint16(w + hBlank),
		Vdisplay: uint16(h), Vsync_start: uint16(h + vFront), Vsync_end: uint16(h + vFront + vSync), Vtotal: uint16(h + vFront + vSync + vBack),
		Vrefresh: uint32(hz), Flags: ModeFlagPhsync | ModeFlagNvsync, Type: ModeTypeDriver,
	}
	m.Clock = uint32((int(m.Htotal)*int(m.Vtotal)*hz + 500) / 1000)
	if preferred {
		m.Type |= ModeTypePreferred
	}
	m.SetName()
	return m
}

// SetName names m after its size.
func (m *ModeInfo) SetName() {
	clear(m.Name[:])
	setText(m.Name[:], fmt.Sprintf("%dx%d", m.Hdisplay, m.Vdisplay))
}

// String is "1024x768 at 60 Hz".
func (m ModeInfo) String() string {
	return fmt.Sprintf("%dx%d at %d Hz", m.Hdisplay, m.Vdisplay, m.Vrefresh)
}

var connectorNames = map[uint32]string{
	ModeConnectorUnknown: "Unknown", ModeConnectorVga: "VGA", ModeConnectorHdmia: "HDMI-A",
	ModeConnectorDisplayPort: "DP", ModeConnectorEDP: "eDP", ModeConnectorVirtual: "Virtual",
}

// out is an output with its objects' numbers and its clock.
type out struct {
	o       Output
	index   int
	typ     uint32 // connector's
	typeID  uint32 // the nth of its kind, from 1
	encKind uint32

	crtc, encoder, connector, primary, cursor uint32

	mon       Monitor // kms.mu
	edid      *blob
	formats   [2][]uint32 // primary, cursor
	inFormats [2]*blob
	tick      ticker
	pending   chan struct{} // the last change is not seen yet; kms.mu
}

func (o *out) name() string { return fmt.Sprintf("%s-%d", connectorNames[o.typ], o.typeID) }

func (o *out) plane(id uint32) int {
	if id == o.cursor {
		return 1
	}
	return 0
}
