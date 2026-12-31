package usb

// video_test.go - W60-S07: a real camera's descriptors read, pictures put
// together from packets with every way they go wrong, the setting chosen
// for the bus, and a camera run by hand over both kinds of endpoint.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"testing"
	"time"

	"burrow/kernel/v4l2"
)

func realVideo(t testing.TB, name string) videoFunction {
	t.Helper()
	c := realConfig(t, name)
	for _, ifc := range c.Interfaces {
		if ifc.Class == ClassVideo && ifc.SubClass == subclassVideoCtl {
			return parseVideo(c, ifc)
		}
	}
	t.Fatal("no video function")
	return videoFunction{}
}

func TestLogitechC920(t *testing.T) {
	f := realVideo(t, "logitech-c920")
	if f.uvc != 0x0100 || f.unit != 3 || f.settings != 0x175B || len(f.formats) != 2 { // the third is H.264
		t.Fatalf("uvc %x, unit %d, settings %x, %d formats", f.uvc, f.unit, f.settings, len(f.formats))
	}
	plain, jpeg := f.formats[0], f.formats[1]
	if plain.FourCC != v4l2.FourCC("YUYV") || plain.index != 1 || len(plain.Sizes) != 19 {
		t.Errorf("plain: %q index %d, %d sizes", plain.Name, plain.index, len(plain.Sizes))
	}
	s := plain.Sizes[0]
	if s.Width != 640 || s.Height != 480 || s.Bytes != 614400 || s.Default != 333333 ||
		!slices.Equal(s.Rates, []uint32{333333, 416666, 500000, 666666, 1000000, 1333333, 2000000}) {
		t.Errorf("first size: %+v", s)
	}
	if !jpeg.Compressed || jpeg.FourCC != v4l2.FourCC("MJPG") || len(jpeg.Sizes) == 0 {
		t.Errorf("jpeg: %+v", jpeg.Format)
	}
	last := jpeg.Sizes[len(jpeg.Sizes)-1]
	if last.Width != 1920 || last.Height != 1080 {
		t.Errorf("largest: %+v", last)
	}
	// The alternate settings: the narrowest that is wide enough.
	for _, c := range []struct{ payload, carries int }{{100, 192}, {192, 192}, {193, 384}, {3060, 3060}, {5000, 3060}} {
		_, ep, ok := pickSetting(plain.ifc, c.payload)
		if !ok || isoCarries(ep) != c.carries {
			t.Errorf("payload %d: %d bytes, %v", c.payload, isoCarries(ep), ok)
		}
	}
}

func FuzzVideo(f *testing.F) {
	for _, c := range [][]byte{{9, 2, 18, 0, 1, 1, 0, 0, 0, 9, 4, 0, 0, 0, 14, 1, 0, 0}} {
		f.Add(c)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := ParseConfig(b)
		if err != nil {
			return
		}
		for _, ifc := range c.Interfaces {
			for _, vf := range parseVideo(c, ifc).formats {
				if len(vf.Sizes) == 0 || len(vf.Sizes) != len(vf.frames) {
					t.Fatal("a format without sizes")
				}
				for _, s := range vf.Sizes {
					if s.Bytes < 1 || s.Bytes > maxPictureBytes || len(s.Rates) == 0 {
						t.Fatalf("%+v", s)
					}
				}
				pickSetting(vf.ifc, 1000)
			}
		}
	})
}

// packet is a payload: two bytes of header and data.
func packet(info byte, data ...byte) []byte { return append([]byte{2, info}, data...) }

func TestPictures(t *testing.T) {
	jpeg := func(b ...byte) []byte { return append([]byte{0xFF, 0xD8}, b...) }
	for _, c := range []struct {
		name  string
		exact bool
		in    [][]byte
		want  [][]byte
	}{
		{"two in two packets each", true,
			[][]byte{packet(0, 1, 2), packet(2, 3, 4), packet(1, 5, 6), packet(3, 7, 8)}, [][]byte{{1, 2, 3, 4}, {5, 6, 7, 8}}},
		{"no end said, the next one says it", true,
			[][]byte{packet(0, 1, 2, 3, 4), packet(1, 5)}, [][]byte{{1, 2, 3, 4}}},
		{"empty packets and headers alone", true,
			[][]byte{{}, packet(0), packet(0, 1, 2), {}, packet(0, 3, 4), packet(2)}, [][]byte{{1, 2, 3, 4}}},
		{"what comes after the end is not wanted", true,
			[][]byte{packet(2, 1, 2, 3, 4), packet(0, 9), packet(3, 5, 6, 7, 8)}, [][]byte{{1, 2, 3, 4}, {5, 6, 7, 8}}},
		{"one lost, the next is whole", true,
			[][]byte{packet(0, 1, 2), nil, packet(2, 3, 4), packet(3, 5, 6, 7, 8)}, [][]byte{{5, 6, 7, 8}}},
		{"too short, too long", true,
			[][]byte{packet(2, 1, 2), packet(3, 1, 2, 3, 4, 5), packet(2, 5, 6, 7, 8)}, [][]byte{{5, 6, 7, 8}}},
		{"the camera says it is wrong", true,
			[][]byte{packet(0x42, 1, 2, 3, 4), packet(3, 5, 6, 7, 8)}, [][]byte{{5, 6, 7, 8}}},
		{"a JPEG is as long as it is", false,
			[][]byte{packet(2, jpeg(1)...), packet(3, 1, 2, 3), packet(2, jpeg(5, 6)...)}, [][]byte{jpeg(1), jpeg(5, 6)}},
		{"a header longer than the packet", true, [][]byte{{9, 2, 1}, {1, 1}, packet(2, 1, 2, 3, 4)}, [][]byte{{1, 2, 3, 4}}},
	} {
		var got [][]byte
		p := newPictures(4, c.exact, func() time.Duration { return 0 }, func(b []byte, _ time.Duration) { got = append(got, bytes.Clone(b)) })
		for _, b := range c.in {
			p.packet(b)
		}
		if !slices.EqualFunc(got, c.want, bytes.Equal) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// camera is the C920 on a device the test runs.
func camera(t *testing.T, payload uint32) (*webcam, *fakeAudio) {
	d := newFakeAudio()
	d.answers["a1 81 0100 0001"] = binary.LittleEndian.AppendUint32(append([]byte{1, 0, 1, 2, 0x15, 0x16, 5, 0}, make([]byte, 14)...), payload)
	return &webcam{dev: d, f: realVideo(t, "logitech-c920"), warn: t.Logf, bulk: map[uint8]*bulkStream{}}, d
}

func TestCameraOnTheBus(t *testing.T) {
	c, d := camera(t, 192)
	c.f.formats[0].Sizes[1].Bytes = 4 // a small picture
	var got [][]byte
	m := v4l2.Mode{Size: 1, Rate: 333333}
	if err := c.Start(m, func(b []byte, _ time.Duration) { got = append(got, bytes.Clone(b)) }); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		fmt.Sprintf("21 01 0100 0001 0100010215160500%036x", 0), // probe: format 1, size 2, a thirtieth
		"21 01 0200 0001 01000102151605000000000000000000000000000000c0000000",
		"01 0b 0001 0001 "} { // setting 1, of 192 bytes
		if !d.said(want) {
			t.Errorf("not asked: %s\n%v", want, d.asked)
		}
	}
	p := d.pipe(0x81)
	if p == nil || p.plan.Packets != 4 || !p.on {
		t.Fatalf("pipe %+v", p)
	}
	p.plan.Got(packet(2, 1, 2, 3, 4))
	c.Stop()
	if len(got) != 1 || !p.isClosed() || !d.said("01 0b 0000 0001 ") {
		t.Errorf("%d pictures, closed %v, asked %v", len(got), p.isClosed(), d.asked)
	}
}

func TestCameraRefusesAnotherSize(t *testing.T) {
	c, _ := camera(t, 192)
	if err := c.Start(v4l2.Mode{Size: 5, Rate: 333333}, nil); err == nil {
		t.Error("started with a size the camera did not agree to")
	}
}

func TestCameraSettings(t *testing.T) {
	c, d := camera(t, 192)
	for i, v := range []string{"82", "83", "84", "87", "81"} { // min, max, step, default, now
		d.answers["a1 "+v+" 0200 0300"] = [][]byte{{0xC0, 0xFF}, {64, 0}, {1, 0}, {0, 0}, {0xF6, 0xFF}}[i]
	}
	d.answers["a1 87 0500 0300"], d.answers["a1 87 0b00 0300"] = []byte{2}, []byte{1}
	all := c.Controls() // the others do not answer
	if len(all) != 3 || all[0].Min != -64 || all[0].Max != 64 || all[2].Max != 2 {
		t.Fatalf("%+v", all)
	}
	if v, err := c.Get(v4l2.Brightness); v != -10 || err != nil {
		t.Errorf("brightness %d, %v", v, err)
	}
	if err := c.Set(v4l2.Brightness, -3); err != nil || !d.said("21 01 0200 0300 fdff") {
		t.Errorf("%v, asked %v", err, d.asked)
	}
}

// handPipe gives what the test puts in.
type handPipe struct{ in chan []byte }

func (p handPipe) Transfer(b []byte) (int, error) {
	x, ok := <-p.in
	if !ok {
		return 0, ErrStall
	}
	return copy(b, x), nil
}

func TestCameraInBulk(t *testing.T) {
	p := handPipe{make(chan []byte)}
	b, err := newBulkStream(p)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan int, 9)
	b.start(2*bulkPart, func(x []byte) { got <- len(x) })
	whole := make([]byte, bulkPart)
	for _, n := range []int{100, bulkPart, bulkPart, bulkPart, 7} { // a short one, one as agreed, one ended early
		p.in <- whole[:n]
	}
	for _, want := range []int{100, 2 * bulkPart, bulkPart + 7} {
		if n := <-got; n != want {
			t.Errorf("a payload of %d bytes, want %d", n, want)
		}
	}
	b.stop()
	b.start(2*bulkPart, func(x []byte) { got <- len(x) })
	for range bulkAhead + 1 { // what was queued before, and the rest of a payload
		p.in <- whole
	}
	p.in <- whole[:9]
	p.in <- whole[:50]
	if n := <-got; n != 50 {
		t.Errorf("after a new start %d bytes, want 50", n)
	}
	b.stop()
	p.in <- whole // the one it was waiting for
	b.end()
	close(p.in)
	select {
	case n := <-got:
		t.Errorf("%d bytes after the stop", n)
	case <-time.After(20 * time.Millisecond):
	}
}
