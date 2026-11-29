package usb

import (
	"fmt"
	"testing"
)

// gamepadDesc is a generic USB gamepad's report descriptor, as the cheap
// DirectInput pads write it: four 8-bit axes (X, Y, Z, Rz), an 8-way hat
// with a null state, 12 buttons, padding; reports of 7 bytes, no ids.
var gamepadDesc = []byte{
	0x05, 0x01, 0x09, 0x05, 0xA1, 0x01, // Generic Desktop, Game Pad, Application
	0x09, 0x30, 0x09, 0x31, 0x09, 0x32, 0x09, 0x35, // X Y Z Rz
	0x15, 0x00, 0x26, 0xFF, 0x00, 0x75, 0x08, 0x95, 0x04, 0x81, 0x02,
	0x09, 0x39, 0x15, 0x00, 0x25, 0x07, 0x75, 0x04, 0x95, 0x01, 0x81, 0x42, // hat, null state
	0x75, 0x04, 0x95, 0x01, 0x81, 0x03, // padding
	0x05, 0x09, 0x19, 0x01, 0x29, 0x0C, 0x15, 0x00, 0x25, 0x01, 0x75, 0x01, 0x95, 0x0C, 0x81, 0x02,
	0x75, 0x04, 0x95, 0x01, 0x81, 0x03,
	0xC0,
}

// joystickDesc: a joystick with report id 1, a physical collection, signed
// 16-bit X and Y, four buttons; a vendor page field it must skip.
var joystickDesc = []byte{
	0x05, 0x01, 0x09, 0x04, 0xA1, 0x01, 0x85, 0x01,
	0x09, 0x01, 0xA1, 0x00, 0x09, 0x30, 0x09, 0x31, 0x16, 0x01, 0x80, 0x26, 0xFF, 0x7F,
	0x75, 0x10, 0x95, 0x02, 0x81, 0x02, 0xC0,
	0x05, 0x09, 0x19, 0x01, 0x29, 0x04, 0x15, 0x00, 0x25, 0x01, 0x75, 0x01, 0x95, 0x04, 0x81, 0x02,
	0x06, 0x00, 0xFF, 0x09, 0x20, 0x75, 0x04, 0x95, 0x01, 0x81, 0x02, // vendor page
	0xC0,
}

var mouseDesc = []byte{0x05, 0x01, 0x09, 0x02, 0xA1, 0x01, 0x09, 0x01, 0xA1, 0x00, 0x05, 0x09, 0x19, 0x01, 0x29, 0x03,
	0x15, 0x00, 0x25, 0x01, 0x95, 0x03, 0x75, 0x01, 0x81, 0x02, 0xC0, 0xC0}

func decode(r Report, rep []byte) []string {
	var out []string
	NewDecoder(r).Feed(rep, func(typ, code uint16, v int32) { out = append(out, fmt.Sprintf("%d:%#x=%d", typ, code, v)) })
	return out
}

func TestParseGamepad(t *testing.T) {
	r, err := ParseReport(gamepadDesc)
	if err != nil {
		t.Fatal(err)
	}
	if r.Application != usagePad || len(r.Fields) != 4+1+12 || r.HasIDs {
		t.Fatalf("application %#x, %d fields, ids %v", r.Application, len(r.Fields), r.HasIDs)
	}
	if f := r.Fields[4]; f.Usage != usageHat || f.Bit != 32 || f.Size != 4 || f.LogMax != 7 {
		t.Fatalf("hat %+v", f)
	}
	if f := r.Fields[5]; f.Page != pageButton || f.Usage != 1 || f.Bit != 40 {
		t.Fatalf("first button %+v", f)
	}
	info := r.Info("pad", 0x79, 0x11, 0x106)
	if len(info.Keys) != 12 || info.Keys[0] != btnPad || len(info.Abs) != 6 || info.Abs[0].Max != 255 {
		t.Fatalf("info %+v", info)
	}
	// centred sticks, the hat at east (2), buttons 1 and 10
	got := fmt.Sprint(decode(r, []byte{0x80, 0x80, 0x80, 0x80, 0x02, 0x01, 0x02}))
	want := "[3:0x0=128 3:0x1=128 3:0x2=128 3:0x5=128 3:0x10=1 3:0x11=0 1:0x130=1 1:0x131=0 1:0x132=0 1:0x133=0 1:0x134=0 1:0x135=0 1:0x136=0 1:0x137=0 1:0x138=0 1:0x139=1 1:0x13a=0 1:0x13b=0 0:0x0=0]"
	if got != want {
		t.Fatalf("decoded\n%s\nwant\n%s", got, want)
	}
	if got := fmt.Sprint(decode(r, []byte{0, 0, 0, 0, 0x0F, 0, 0})); got[:20] != "[3:0x0=0 3:0x1=0 3:0" || !contains(got, "3:0x10=0 3:0x11=0") {
		t.Fatalf("the null hat: %s", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestParseJoystick(t *testing.T) {
	r, err := ParseReport(joystickDesc)
	if err != nil {
		t.Fatal(err)
	}
	if r.Application != usageJoy || !r.HasIDs || len(r.Fields) != 7 || r.Fields[6].Page != 0xFF00 { // the vendor field kept, mapped to nothing
		t.Fatalf("application %#x ids %v fields %+v", r.Application, r.HasIDs, r.Fields)
	}
	if f := r.Fields[0]; f.LogMin != -32767 || f.LogMax != 32767 || f.Size != 16 {
		t.Fatalf("X %+v", f)
	}
	d := NewDecoder(r)
	var out []string
	emit := func(typ, code uint16, v int32) { out = append(out, fmt.Sprintf("%d:%#x=%d", typ, code, v)) }
	d.Feed([]byte{1, 0x01, 0x80, 0xFF, 0x7F, 0x05}, emit) // X -32767, Y 32767, buttons 1 and 3
	d.Feed([]byte{2, 0, 0, 0, 0, 0}, emit)                // another report id: nothing
	d.Feed([]byte{1, 0x01, 0x80, 0xFF, 0x7F, 0x04}, emit) // button 1 up
	want := "[3:0x0=-32767 3:0x1=32767 1:0x120=1 1:0x121=0 1:0x122=1 1:0x123=0 0:0x0=0 1:0x120=0 0:0x0=0]"
	if got := fmt.Sprint(out); got != want {
		t.Fatalf("decoded\n%s\nwant\n%s", got, want)
	}
}

func TestParseRefusesMouse(t *testing.T) {
	if _, err := ParseReport(mouseDesc); err == nil {
		t.Fatal("a mouse's descriptor was taken for a pad")
	}
	if _, err := ParseReport(gamepadDesc[:9]); err == nil {
		t.Fatal("a cut descriptor was taken")
	}
}
