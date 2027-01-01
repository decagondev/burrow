package display

import (
	"errors"
	"runtime"
	"testing"
	"time"

	"burrow/kernel/drm"
)

var console = Picture{At: 0x40000, Width: 1920, Height: 1080, Pitch: 7680}

func take(t *testing.T, gen Generation, l link, port Port, prepare func(f *fakeChip)) (*Screen, *fakeChip, *fakeMemory) {
	t.Helper()
	drm.NewMemory = newPages
	f, m := newFake(t, gen), newMemory(t)
	tr := 0
	if l == linkPanel {
		tr = panelTrans
	}
	f.light(0, tr, port, l, console)
	if prepare != nil {
		prepare(f)
	}
	s, err := Take(f, gen, m, console)
	if err != nil {
		t.Fatal(err)
	}
	return s, f, m
}

func framebuffer(w, h int) *drm.Framebuffer {
	pitch := (w*4 + 63) &^ 63
	mem, _ := newPages(int64(pitch * h))
	return &drm.Framebuffer{Width: w, Height: h, Pitch: pitch, Format: drm.FormatXrgb8888, Object: &drm.Object{Mem: mem, Bytes: int64(pitch * h)}}
}

func full(fb *drm.Framebuffer) drm.Frame {
	return drm.Frame{On: true, Fresh: true, FB: fb, Src: drm.Rect{W: 1920, H: 1080}}
}

func TestTake(t *testing.T) {
	for _, gen := range []Generation{Haswell, Gen9} {
		s, f, m := take(t, gen, linkHDMI, 1, func(f *fakeChip) {
			f.reg[regCompress] = enable | 5
			f.light(2, 2, 3, linkHDMI, Picture{At: 0x900000, Width: 1920, Height: 1080, Pitch: 7680}) // not the console
		})
		if len(s.pipes) != 1 || s.mode.Hdisplay != 1920 || s.mode.Vsync_end != 1089 || s.mode.Htotal != 2200 {
			t.Fatalf("%v: %+v", s, s.mode)
		}
		if hz := time.Second / s.period; hz < 245 || hz > 255 {
			t.Errorf("%d pictures a second", hz)
		}
		if f.reg[regCompress] != 5 {
			t.Error("the compressed picture stays")
		}
		before := readPlane(f, gen, 0)
		a, b := framebuffer(1920, 1080), framebuffer(1920, 1200)
		for i, fb := range []*drm.Framebuffer{a, b, a} {
			fr := full(fb)
			fr.Src.Y = i * 8 % 16
			if err := s.Show(fr); err != nil {
				t.Fatal(err)
			}
			p := readPlane(f, gen, 0)
			frames, _ := fb.Object.Mem.Frames()
			if m.leads[p.surface] != frames[0] || m.leads[p.surface+pageBytes*200] != frames[200] {
				t.Errorf("it shows %#x", m.leads[p.surface])
			}
			if m.flushed[frames[fr.Src.Y*fb.Pitch/pageBytes+5]] == 0 {
				t.Error("the picture is still in the processor's caches")
			}
			if p.offset != uint32(fr.Src.Y)<<16 || p.ctl&(1<<30) == 0 {
				t.Errorf("plane %+v", p)
			}
			if last := f.wrote[len(f.wrote)-1]; last != regSurface {
				t.Errorf("register %#x goes last", last)
			}
			for end := time.Now().Add(time.Second); !s.Seen() && time.Now().Before(end); {
				time.Sleep(time.Millisecond)
			}
			if !s.Seen() {
				t.Error("never seen")
			}
		}
		s.Show(drm.Frame{})
		if f.reg[regPlane]&enable != 0 {
			t.Error("a dark screen shows a picture")
		}
		s.Release()
		if got := readPlane(f, gen, 0); got != before {
			t.Errorf("the console's %+v became %+v", before, got)
		}
		if f.reg[ofPipe(regSurface, 2)] != 0x900000 {
			t.Error("another pipe was touched")
		}
	}
}

func TestBeat(t *testing.T) {
	s, f, _ := take(t, Haswell, linkHDMI, 1, nil)
	for range 50 {
		last, period := s.Beat()
		off := (last - f.start) % fakePeriod
		if off > fakePeriod/2 {
			off -= fakePeriod
		}
		if period < 3920*time.Microsecond || period > 4080*time.Microsecond {
			t.Fatalf("each picture takes %v", period)
		}
		if late := off > 300*time.Microsecond || off < -300*time.Microsecond; late && runtime.NumCPU() > 1 {
			t.Fatalf("a picture began %v late, each takes %v", off, period)
		}
		time.Sleep(700 * time.Microsecond)
	}
}

// TestBUG0350LateIsNotLong: a measurement interrupted again and again still
// tells how long a picture takes.
func TestBUG0350LateIsNotLong(t *testing.T) {
	for range 5 {
		s, _, _ := take(t, Haswell, linkHDMI, 1, func(f *fakeChip) { f.late = 1500 * time.Microsecond })
		if off := s.period - fakePeriod; off > 40*time.Microsecond || off < -40*time.Microsecond {
			t.Errorf("a picture takes %v, measured %v", fakePeriod, s.period)
		}
	}
}

func TestTwoMonitors(t *testing.T) {
	s, f, _ := take(t, Haswell, linkHDMI, 1, func(f *fakeChip) { f.light(1, 1, 4, linkVGA, console) })
	if len(s.pipes) != 2 {
		t.Fatal(s)
	}
	s.Show(full(framebuffer(1920, 1080)))
	if a, b := f.reg[regSurface], f.reg[ofPipe(regSurface, 1)]; a != b || a == console.At {
		t.Errorf("one shows %#x, the other %#x", a, b)
	}
}

func TestNotHere(t *testing.T) {
	try := func(name string, want error, prepare func(f *fakeChip)) {
		f := newFake(t, Gen9)
		prepare(f)
		if _, err := Take(f, Gen9, newMemory(t), console); err == nil || want != nil && !errors.Is(err, want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	try("nothing lit", ErrNotHere, func(f *fakeChip) {})
	try("another picture", ErrNotHere, func(f *fakeChip) {
		f.light(0, 0, 1, linkHDMI, Picture{At: 0x80000, Width: 1920, Height: 1080, Pitch: 7680})
	})
	try("tiles", ErrNotHere, func(f *fakeChip) { f.light(0, 0, 1, linkHDMI, console); f.reg[regPlane] |= tiledX9 })
	try("interlaced", ErrNotHere, func(f *fakeChip) { f.light(0, 0, 1, linkHDMI, console); f.reg[regConf] |= confLaced })
	try("stopped", nil, func(f *fakeChip) { f.light(0, 0, 1, linkHDMI, console); f.stuck = true })
}

func TestCursor(t *testing.T) {
	s, f, m := take(t, Haswell, linkHDMI, 1, func(f *fakeChip) { f.reg[regMarks] = 0x550000 })
	cur := framebuffer(32, 16)
	cur.Object.Mem.WriteAt([]byte{1, 2, 3, 4}, 0)
	fr := full(framebuffer(1920, 1080))
	fr.Cursor, fr.CursorX, fr.CursorY, fr.CursorFresh = cur, -3, 40, true
	if err := s.Show(fr); err != nil {
		t.Fatal(err)
	}
	if f.reg[regCursor] != cursor64 || f.reg[regCursorPos] != 40<<16|cursorSignX|3 || f.reg[regMarks] != 0x550006 {
		t.Errorf("cursor %#x at %#x, marks %#x", f.reg[regCursor], f.reg[regCursorPos], f.reg[regMarks])
	}
	at := f.reg[regCursorAt]
	if b := s.cur.mem[s.cur.shown].(*pages); m.leads[at] != b.pa || b.b[0] != 1 || b.b[3] != 4 || m.flushed[b.pa] == 0 {
		t.Error("another cursor")
	}
	fr.Fresh, fr.CursorFresh, fr.CursorX = false, false, 1900
	wrote := len(f.wrote)
	s.Show(fr)
	if f.reg[regCursorAt] != at || len(f.wrote)-wrote != 3 {
		t.Error("moving it does more than move it")
	}
	fr.CursorFresh = true
	s.Show(fr)
	if f.reg[regCursorAt] == at {
		t.Error("a new shape is drawn where the old one is seen")
	}
	fr.CursorX = 1920
	s.Show(fr)
	if f.reg[regCursor] != 0 {
		t.Error("it is on though it is off the screen")
	}
}

func TestWindow(t *testing.T) {
	m := newMemory(t)
	w, err := newWindow(m, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	mk := func() []uint64 { p, _ := newPages(1 << 20); f, _ := p.Frames(); return f }
	all := map[int][]uint64{}
	for i := range 60 {
		k := i * 7 % 13
		if all[k] == nil {
			all[k] = mk()
		}
		prev := w.live[0]
		at, err := w.place(k, all[k])
		if err != nil {
			t.Fatal(err)
		}
		for j, pa := range all[k] {
			if m.leads[at+uint32(j)*pageBytes] != pa {
				t.Fatalf("picture %d is not where it is said to be", k)
			}
		}
		if prev != nil { // the one before may still be on the screen
			for _, p := range w.places {
				if p.key == prev {
					prev = nil
				}
			}
			if prev != nil {
				t.Fatal("the picture before lost its place")
			}
		}
		if i%9 == 8 {
			w.forget(k)
		}
	}
	if _, err := w.place("big", make([]uint64, 4096)); err != errNoRoom {
		t.Error(err)
	}
}

func TestDamage(t *testing.T) {
	s, _, m := take(t, Gen9, linkHDMI, 1, nil)
	fb := framebuffer(1920, 1080)
	s.Show(full(fb))
	frames, _ := fb.Object.Mem.Frames()
	clear(m.flushed)
	fr := full(fb)
	fr.Dirty = []drm.Rect{{X: 5, Y: 100, W: 10, H: 3}, {X: 0, Y: 110, W: 1, H: 1}}
	s.Show(fr)
	first, last := 100*7680/pageBytes, (111*7680-1)/pageBytes
	if len(m.flushed) != last-first+1 || m.flushed[frames[first]] != 1 || m.flushed[frames[last]] != 1 {
		t.Errorf("%d pages written back", len(m.flushed))
	}
}
