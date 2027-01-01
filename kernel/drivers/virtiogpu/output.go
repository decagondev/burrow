package virtiogpu

// output.go - one screen: the modes its window suggests, what is shown on
// it, the cursor, and going back to the text console.

import (
	"syscall"

	"burrow/kernel/drm"
)

const (
	cursorSide       = 64
	scanoutInfoBytes = 24 // struct virtio_gpu_display_one
	hz               = 60
)

// sizes are offered beside the window's own.
var sizes = [][2]int{{1920, 1200}, {1920, 1080}, {1600, 900}, {1440, 900}, {1280, 1024}, {1280, 800}, {1280, 720}, {1024, 768}, {800, 600}, {640, 480}}

type output struct {
	g     *GPU
	index int

	// Show's and Release's, which never overlap.
	shown   *picture
	src     drm.Rect
	cursor  *picture // ours: 64 x 64 whatever the program's is
	pages   []page
	visible bool
}

func (*output) Kind() (uint32, uint32) { return drm.ModeConnectorVirtual, drm.ModeEncoderVirtual }

func (*output) Formats() (primary, cursor []uint32) {
	return []uint32{drm.FormatXrgb8888, drm.FormatArgb8888}, []uint32{drm.FormatArgb8888}
}

func (*output) ModeOK(m *drm.ModeInfo) bool { return m.Hdisplay >= 16 && m.Vdisplay >= 16 }

// Monitor asks the device for the window.
func (o *output) Monitor() drm.Monitor {
	b, err := o.g.do(command(cmdDisplayInfo), maxScanouts*scanoutInfoBytes)
	if err != nil {
		return drm.Monitor{}
	}
	b = b[o.index*scanoutInfoBytes:]
	w, h, enabled := int(le.Uint32(b[8:])), int(le.Uint32(b[12:])), le.Uint32(b[16:]) != 0
	if !enabled || w < 16 || h < 16 {
		return drm.Monitor{}
	}
	m := drm.Monitor{Connected: true, Modes: []drm.ModeInfo{drm.NewMode(w, h, hz, true)}, EDID: o.edid()}
	for _, s := range sizes {
		if s != [2]int{w, h} {
			m.Modes = append(m.Modes, drm.NewMode(s[0], s[1], hz, false))
		}
	}
	return m
}

// edid is what the window says of itself, as a monitor does.
func (o *output) edid() []byte {
	if !o.g.edid {
		return nil
	}
	b, err := o.g.do(command(cmdGetEDID, uint32(o.index), uint32(0)), 8+edidMax)
	if err != nil {
		return nil
	}
	const block, more = 128, 126 // the first block says how many follow it
	n, b := min(int(le.Uint32(b)), edidMax), b[8:]
	return b[:min(n, block*(1+int(b[more])))] // the device pads it to 1024
}

// rect is r as commands have it.
func rect(r drm.Rect) []any { return []any{uint32(r.X), uint32(r.Y), uint32(r.W), uint32(r.H)} }

func (o *output) scanout(p *picture, r drm.Rect) error {
	id := uint32(0)
	if p != nil {
		id = p.id
	}
	_, err := o.g.do(command(cmdSetScanout, append(rect(r), uint32(o.index), id)...), 0)
	return err
}

// upload brings r of p from our memory to the device's copy.
func (g *GPU) upload(p *picture, r drm.Rect) error {
	if p.drawn {
		return nil
	}
	_, err := g.do(command(cmdTransfer2D, append(rect(r), uint64(r.Y*p.pitch+r.X*4), p.id, uint32(0))...), 0)
	return err
}

func (g *GPU) flush(p *picture, r drm.Rect) error {
	_, err := g.do(command(cmdFlush, append(rect(r), p.id, uint32(0))...), 0)
	return err
}

// Show makes f what the window has.
func (o *output) Show(f drm.Frame) error {
	if !f.On || f.FB == nil {
		o.shown = nil
		o.hideCursor()
		return o.scanout(nil, drm.Rect{})
	}
	p, ok := f.FB.Object.Priv.(*picture)
	if !ok {
		return syscall.EINVAL
	}
	moved := o.shown != p || o.src != f.Src
	if f.Fresh || moved {
		dirty := f.Dirty
		if dirty == nil || moved {
			dirty = []drm.Rect{f.Src}
		}
		for _, r := range dirty {
			if r, ok := r.Within(f.Src); ok {
				if err := o.g.upload(p, r); err != nil {
					return err
				}
			}
		}
		if moved {
			if err := o.scanout(p, f.Src); err != nil {
				return err
			}
			o.shown, o.src = p, f.Src
		}
		for _, r := range dirty {
			if r, ok := r.Within(f.Src); ok {
				if err := o.g.flush(p, r); err != nil {
					return err
				}
			}
		}
	}
	return o.showCursor(f)
}

func (o *output) cursorCommand(typ uint32, id uint32, f drm.Frame) error {
	return o.g.cursorQ.send(command(typ, uint32(o.index), uint32(int32(f.CursorX+f.HotX)), uint32(int32(f.CursorY+f.HotY)), uint32(0),
		id, uint32(f.HotX), uint32(f.HotY), uint32(0)), headerBytes, nil)
}

func (o *output) hideCursor() {
	if o.visible {
		o.visible = false
		o.cursorCommand(cmdUpdateCursor, 0, drm.Frame{})
	}
}

// showCursor moves the cursor, or gives it a new picture first.
func (o *output) showCursor(f drm.Frame) error {
	if f.Cursor == nil {
		o.hideCursor()
		return nil
	}
	if o.visible && !f.CursorFresh {
		return o.cursorCommand(cmdMoveCursor, o.cursor.id, f) // 0 would hide it
	}
	if err := o.cursorPicture(f.Cursor); err != nil {
		return err
	}
	o.visible = true
	return o.cursorCommand(cmdUpdateCursor, o.cursor.id, f)
}

// cursorPicture copies fb into ours, clear around it.
func (o *output) cursorPicture(fb *drm.Framebuffer) error {
	const pitch = cursorSide * 4
	if o.cursor == nil {
		var mem []run
		for range cursorSide * pitch / pageBytes {
			p, err := o.g.control.page()
			if err != nil {
				return err
			}
			o.pages, mem = append(o.pages, p), append(mem, run{p.pa, pageBytes})
		}
		p := &picture{id: o.g.resource(), pitch: pitch, height: cursorSide}
		if err := o.g.create(p, formatBGRA, mem); err != nil {
			return err
		}
		o.cursor = p
	}
	for y := range cursorSide {
		row := o.pages[y*pitch/pageBytes].mem[y*pitch%pageBytes:][:pitch]
		clear(row)
		if y < fb.Height {
			if _, err := fb.Object.Mem.ReadAt(row[:min(fb.Width, cursorSide)*4], int64(fb.Offset+y*fb.Pitch)); err != nil {
				return err
			}
		}
	}
	return o.g.upload(o.cursor, drm.Rect{W: cursorSide, H: cursorSide})
}

// Release shows the text console again, or nothing.
func (o *output) Release() {
	o.hideCursor()
	o.shown = nil
	if c := o.g.console; c != nil && o.index == 0 {
		c.show(o)
		return
	}
	o.scanout(nil, drm.Rect{})
}
