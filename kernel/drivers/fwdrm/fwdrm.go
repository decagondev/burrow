// Package fwdrm is /dev/dri on a PC whose graphics chip has no driver here
// (W61-S03; Linux's simpledrm): the one screen and the one mode the firmware
// set. A program draws in ordinary memory and says what it changed, and that
// is copied to the framebuffer. It never changes the mode, and there is
// nothing to draw with but the CPU. Docs: ADR-0023.
package fwdrm

import (
	"encoding/binary"
	"image"
	"syscall"

	"burrow/kernel/drm"
	"burrow/kernel/gfx"
)

const hz = 60

// Driver drives fb.
type Driver struct {
	fb  *gfx.Framebuffer
	row []byte // one row in the program's format, when fb has another
}

// New makes the driver of the framebuffer fb.
func New(fb *gfx.Framebuffer) *Driver { return &Driver{fb: fb, row: make([]byte, fb.Width*4)} }

func (d *Driver) Info() drm.Info {
	return drm.Info{Name: "simpledrm", Desc: "the firmware's framebuffer", Date: "20270101", Version: [3]int32{1, 0, 0},
		Unique: "simple-framebuffer.0", PreferShadow: true, Modifiers: true, Console: true,
		Bus: drm.Bus{Path: "platform/simple-framebuffer.0", Subsystem: "platform"}}
}

func (d *Driver) Outputs() []drm.Output { return []drm.Output{d} }

func (*Driver) Prepare(*drm.Object, *drm.ModeFbCmd2) error { return nil }
func (*Driver) Forget(*drm.Object)                         {}

func (*Driver) Kind() (uint32, uint32) { return drm.ModeConnectorUnknown, drm.ModeEncoderNone }

func (d *Driver) Monitor() drm.Monitor {
	return drm.Monitor{Connected: true, Modes: []drm.ModeInfo{drm.NewMode(d.fb.Width, d.fb.Height, hz, true)}}
}

func (*Driver) Formats() (primary, cursor []uint32) {
	return []uint32{drm.FormatXrgb8888, drm.FormatArgb8888}, nil
}

func (d *Driver) ModeOK(m *drm.ModeInfo) bool {
	return int(m.Hdisplay) == d.fb.Width && int(m.Vdisplay) == d.fb.Height
}

func (*Driver) Release() {} // the console draws on the same framebuffer

// Show copies what changed; a dark screen is a black one.
func (d *Driver) Show(f drm.Frame) error {
	if !f.On || f.FB == nil {
		d.fb.Fill(image.Rect(0, 0, d.fb.Width, d.fb.Height), 0)
		return nil
	}
	if !f.Fresh {
		return nil
	}
	dirty := f.Dirty
	if dirty == nil {
		dirty = []drm.Rect{f.Src}
	}
	for _, r := range dirty {
		r, ok := r.Within(f.Src)
		if !ok {
			continue
		}
		for y := range r.H {
			if err := d.copyRow(f.FB, r.X, r.Y+y, r.W, r.X-f.Src.X, r.Y+y-f.Src.Y); err != nil {
				return err
			}
		}
	}
	return nil
}

// copyRow brings n pixels from x, y of fb to toX, toY of the screen.
func (d *Driver) copyRow(fb *drm.Framebuffer, x, y, n, toX, toY int) error {
	const cpp = 4
	from := int64(fb.Offset + y*fb.Pitch + x*cpp)
	to := d.fb.Mem[toY*d.fb.Pitch+toX*d.fb.Format.Bytes:]
	if d.fb.Format == gfx.XRGB8888 {
		if _, err := fb.Object.Mem.ReadAt(to[:n*cpp], from); err != nil {
			return syscall.EIO
		}
		return nil
	}
	if _, err := fb.Object.Mem.ReadAt(d.row[:n*cpp], from); err != nil {
		return syscall.EIO
	}
	var px [4]byte
	for i := range n {
		p := d.fb.Format.Pack(gfx.Color(binary.LittleEndian.Uint32(d.row[i*cpp:]) & 0xFFFFFF))
		binary.LittleEndian.PutUint32(px[:], p)
		copy(to[i*d.fb.Format.Bytes:], px[:d.fb.Format.Bytes])
	}
	return nil
}
