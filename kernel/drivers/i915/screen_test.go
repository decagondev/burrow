package i915

import (
	"errors"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/bootinfo"
	"burrow/kernel/drivers/i915/display"
	"burrow/kernel/drm"
)

// A laptop's panel on pipe A, as the firmware leaves it: display/'s tests
// have every other kind of screen.
const (
	panelFunc, panelConf = 0x6F400, 0x7F008
	planeControl         = 0x70180
	planeStride          = 0x70188
	planeSurface         = 0x7019C
	planeLive            = 0x701AC
	pictureCount         = 0x70040
	consoleAt            = 0x80000
)

func (f *fakeChip) light(plane, stride uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lit = true
	for off, v := range map[uint32]uint32{panelFunc: 1 << 31, panelConf: 3 << 30, 0x6F000: 799<<16 | 639, 0x6F008: 700<<16 | 660,
		0x6F00C: 524<<16 | 479, 0x6F014: 491<<16 | 489, 0x6001C: 639<<16 | 479,
		planeControl: plane, planeStride: stride, planeSurface: consoleAt} {
		f.regs[off] = v
	}
}

// shine is what the screen does by itself.
func (f *fakeChip) shine(off uint32) {
	switch off {
	case pictureCount:
		f.regs[off] = uint32(drm.Now() / (4 * time.Millisecond))
	case planeLive:
		f.regs[off] = f.regs[planeSurface]
	}
}

// showsPictures takes the screen over and shows a program's buffer on it.
func showsPictures(t *testing.T, f *fakeChip, g *GPU, entry func(at uint32) uint64, cached func(pa uint64) uint64) {
	t.Helper()
	if g.Info().Console || len(g.Outputs()) != 0 {
		t.Error("it has a screen before it took one")
	}
	flushed := map[uint64]int{}
	flush := func(frames []uint64) {
		for _, pa := range frames {
			flushed[pa]++
		}
	}
	at := display.Picture{At: consoleAt, Width: 640, Height: 480, Pitch: 2560}
	elsewhere := at
	elsewhere.At += 0x1000
	if err := g.TakeScreen(elsewhere, flush); !errors.Is(err, display.ErrNotHere) || g.Screen() != nil {
		t.Fatalf("a console that is elsewhere: %v", err)
	}
	if err := g.TakeScreen(at, flush); err != nil {
		t.Fatal(err)
	}
	if !g.Info().Console || !g.Info().Modifiers || len(g.Outputs()) != 1 {
		t.Errorf("%+v", g.Info())
	}
	m := f.memory(300)
	o := &drm.Object{Mem: m, Bytes: 300 * pageBytes}
	fb := &drm.Framebuffer{Width: 640, Height: 480, Pitch: 2560, Format: drm.FormatXrgb8888, Object: o}
	if err := g.screen.Show(drm.Frame{On: true, Fresh: true, FB: fb, Src: drm.Rect{W: 640, H: 480}}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	shown := f.regs[planeSurface]
	f.mu.Unlock()
	if shown == consoleAt {
		t.Fatal("the plane still shows the console")
	}
	for i, pa := range m.pa {
		if e := entry(shown + uint32(i)*pageBytes); e != g.gen.shownEntry(pa) || e == cached(pa) {
			t.Fatalf("page %d is shown by entry %#x", i, e)
		}
		if flushed[pa] != 1 {
			t.Fatalf("page %d was written back %d times", i, flushed[pa])
		}
	}
	g.screen.Release()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.regs[planeSurface] != consoleAt {
		t.Error("the console does not come back")
	}
}

func TestScreenGen9(t *testing.T) {
	f := newChip(t)
	g := f.start(Options{})
	f.light(1<<31|4<<24, 2560/64)
	showsPictures(t, f, g, func(at uint32) uint64 {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.table[at/pageBytes*8]
	}, func(uint64) uint64 { return 0 })
}

func TestScreenHaswell(t *testing.T) {
	f := newChip7(t)
	g := f.start(Options{})
	f.light(1<<31|6<<26, 2560)
	showsPictures(t, f.fakeChip, g, func(at uint32) uint64 {
		f.mu.Lock()
		defer f.mu.Unlock()
		return uint64(f.entries[at/pageBytes])
	}, func(pa uint64) uint64 { return uint64(entry7(pa)) })
}

// TestPrepare: what the screen cannot show is refused when it is made one.
func TestPrepare(t *testing.T) {
	f, g, d, p := card(t)
	c := d.OpenRender()
	add := func(mode uint32) error {
		h := p.buffer(c, 300)
		if mode != tilingNone {
			must(p, c, reqSetTiling, gemTiling{Handle: h, Mode: mode, Stride: 2560})
		}
		return g.Prepare(c.Object(h), &drm.ModeFbCmd2{Width: 640, Height: 480, Pitches: [4]uint32{2560}})
	}
	if err := add(tilingY); err != nil {
		t.Errorf("without a screen: %v", err)
	}
	f.light(1<<31|4<<24, 2560/64)
	if err := g.TakeScreen(display.Picture{At: consoleAt, Width: 640, Height: 480, Pitch: 2560}, nil); err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[uint32]error{tilingNone: nil, tilingX: nil, tilingY: syscall.EINVAL} {
		if err := add(mode); err != want {
			t.Errorf("tiling %d: %v, want %v", mode, err, want)
		}
	}
}

func TestConsolePicture(t *testing.T) {
	fb := bootinfo.Framebuffer{Source: 1, Phys: 0xC000_0000 + consoleAt, Width: 640, Height: 480, Pitch: 2560, BPP: 32}
	if p, ok := consolePicture(fb, 0xC000_0000); !ok || p.At != consoleAt || p.Pitch != 2560 {
		t.Errorf("%+v %v", p, ok)
	}
	for _, base := range []uint64{0, 0xD000_0000} {
		if _, ok := consolePicture(fb, base); ok {
			t.Errorf("seen through %#x", base)
		}
	}
	fb.BPP = 16
	if _, ok := consolePicture(fb, 0xC000_0000); ok {
		t.Error("16 bits a pixel")
	}
}
