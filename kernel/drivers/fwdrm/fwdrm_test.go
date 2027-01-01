package fwdrm

import (
	"testing"

	"burrow/kernel/drm"
	"burrow/kernel/gfx"
)

type mem []byte

func (m mem) ReadAt(b []byte, off int64) (int, error)  { return copy(b, m[off:]), nil }
func (m mem) WriteAt(b []byte, off int64) (int, error) { return copy(m[off:], b), nil }
func (mem) Frames() ([]uint64, error)                  { return nil, nil }
func (mem) Release()                                   {}

func TestShowCopiesWhatChanged(t *testing.T) {
	rgb565 := gfx.Format{Bytes: 2, Red: gfx.Field{Size: 5, Pos: 11}, Green: gfx.Field{Size: 6, Pos: 5}, Blue: gfx.Field{Size: 5}}
	for _, f := range []gfx.Format{gfx.XRGB8888, rgb565} {
		pitch := 8*f.Bytes + 16 // more than a row
		fb, err := gfx.New(make([]byte, 4*pitch), 8, 4, pitch, f)
		if err != nil {
			t.Fatal(err)
		}
		d := New(fb)
		src := make(mem, 8*4*4)
		for i := range 32 {
			src[i*4], src[i*4+1], src[i*4+2] = 0xFF, byte(i*8), 0xFF
		}
		frame := drm.Frame{On: true, Fresh: true, Src: drm.Rect{W: 8, H: 4}, FB: &drm.Framebuffer{Width: 8, Height: 4, Pitch: 32, Object: &drm.Object{Mem: src}},
			Dirty: []drm.Rect{{X: 1, Y: 2, W: 2, H: 9}}}
		if err := d.Show(frame); err != nil {
			t.Fatal(err)
		}
		changed := func(x, y int) bool { return fb.Mem[y*pitch+x*f.Bytes]|fb.Mem[y*pitch+x*f.Bytes+1] != 0 }
		if !changed(1, 2) || !changed(2, 3) || changed(0, 2) || changed(3, 2) || changed(1, 1) {
			t.Errorf("%d-byte pixels: the wrong part changed", f.Bytes)
		}
		frame.Dirty = nil
		d.Show(frame)
		if !changed(0, 0) || !changed(7, 3) {
			t.Error("not all of it")
		}
		if fb.Mem[8*f.Bytes] != 0 {
			t.Error("wrote past a row")
		}
		d.Show(drm.Frame{})
		if changed(1, 2) {
			t.Error("a dark screen is not black")
		}
	}
	d := New(&gfx.Framebuffer{Width: 8, Height: 4})
	if m := d.Monitor().Modes[0]; !d.ModeOK(&m) {
		t.Error("its own mode is refused")
	}
	if m := drm.NewMode(4, 4, 60, false); d.ModeOK(&m) {
		t.Error("another mode is taken")
	}
}
