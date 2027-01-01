package drm

import (
	"bytes"
	"strings"
	"syscall"
	"testing"
)

// Every request's struct is as long as Linux's headers say its code is.
func TestRequestSizesAreLinuxs(t *testing.T) {
	codes := []uint32{ioVersion, ioGetUnique, ioGetMagic, ioGetClient, ioSetVersion, ioGemClose, ioGemFlink, ioGemOpen, ioGetCap,
		ioSetClientCap, ioAuthMagic, ioPrimeHandleToFd, ioPrimeFdToHandle, ioWaitVblank, ioCrtcGetSequence,
		ioCrtcQueueSequence, ioModeGetresources, ioModeGetcrtc, ioModeSetcrtc, ioModeCursor, ioModeGetgamma, ioModeSetgamma,
		ioModeGetencoder, ioModeGetconnector, ioModeGetproperty, ioModeSetproperty, ioModeGetpropblob, ioModeGetfb, ioModeAddfb,
		ioModeRmfb, ioModePageFlip, ioModeDirtyfb, ioModeCreateDumb, ioModeMapDumb, ioModeDestroyDumb, ioModeGetplaneresources,
		ioModeGetplane, ioModeSetplane, ioModeAddfb2, ioModeObjGetproperties, ioModeObjSetproperty, ioModeCursor2, ioModeAtomic,
		ioModeCreatepropblob, ioModeDestroypropblob, ioSyncobjCreate, ioSyncobjDestroy, ioSyncobjHandleToFd, ioSyncobjFdToHandle,
		ioSyncobjWait, ioSyncobjReset, ioSyncobjSignal, ioSyncobjTimelineWait, ioSyncobjQuery, ioSyncobjTransfer,
		ioSyncobjTimelineSignal, ioSyncobjEventfd, ioModeGetfb2, ioModeClosefb}
	for _, code := range codes {
		if got, want := calls[nr(code)].size, int(code>>16&0x3FFF); got != want {
			t.Errorf("%#x: our struct has %d bytes, Linux's %d", code, got, want)
		}
	}
	if len(codes)+2 != len(calls) { // SET_MASTER and DROP_MASTER have none
		t.Errorf("%d requests answered, %d checked", len(calls), len(codes)+2)
	}
}

func TestVersionAndCaps(t *testing.T) {
	d, _, p, _ := newCard(t)
	c := d.open(false)
	v := must(p, c, ioVersion, Version{})
	if v.Name_len != 4 || v.Desc_len != 11 {
		t.Fatalf("lengths %d, %d", v.Name_len, v.Desc_len)
	}
	v.Name = p.alloc(8)
	v = must(p, c, ioVersion, v)
	if got := string(read[byte](p, v.Name, 4)); got != "fake" {
		t.Errorf("name %q", got)
	}
	if q := must(p, c, ioGetCap, GetCap{Capability: CapDumbBuffer}); q.Value != 1 {
		t.Error("no dumb buffers")
	}
	refused(p, c, ioGetCap, GetCap{Capability: 0x99}, syscall.EINVAL)
	if _, err := c.IoctlFor(0xC00464EE, 64, p); err != syscall.EINVAL {
		t.Errorf("an unknown request: %v", err)
	}
	if _, err := c.IoctlFor(0x5401, 64, p); err != syscall.ENOTTY {
		t.Errorf("a terminal's request: %v", err)
	}
}

func TestMasterAndMagic(t *testing.T) {
	d, _, p, _ := newCard(t)
	a, b := d.open(false), d.open(false)
	r := d.open(true)
	refused(p, b, ioModeSetcrtc, ModeCrtc{}, syscall.EACCES)
	refused(p, r, ioModeGetresources, ModeCardRes{}, syscall.EACCES)
	refused(p, b, ioGemOpen, GemOpen{Name: 1}, syscall.EACCES)
	refused(p, a, ioAuthMagic, Auth{Magic: 99}, syscall.EINVAL)
	m := must(p, b, ioGetMagic, Auth{})
	must(p, a, ioAuthMagic, m)
	refused(p, a, ioAuthMagic, m, syscall.EINVAL) // once
	refused(p, b, ioGemOpen, GemOpen{Name: 1}, syscall.ENOENT)

	refused(p, b, ioSetMaster, none{}, syscall.EACCES) // never was, not root
	p.root = true
	refused(p, b, ioSetMaster, none{}, syscall.EBUSY)
	must(p, a, ioDropMaster, none{})
	must(p, b, ioSetMaster, none{})
	p.root = false
	b.Close()
	must(p, a, ioSetMaster, none{}) // was one before
}

func TestBuffersAreTheirClients(t *testing.T) {
	d, drv, p, _ := newCard(t)
	a, b := d.open(false), d.open(false)
	h := must(p, a, ioModeCreateDumb, ModeCreateDumb{Width: 100, Height: 9, Bpp: 32})
	if h.Pitch < 400 || h.Size != pageBytes {
		t.Errorf("pitch %d, size %d", h.Pitch, h.Size)
	}
	off := must(p, a, ioModeMapDumb, ModeMapDumb{Handle: h.Handle}).Offset
	mem, err := a.MapBuffer(off, pageBytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.MapBuffer(off, pageBytes); err != syscall.EACCES {
		t.Errorf("another client maps it: %v", err)
	}
	if _, err := a.MapBuffer(off, 2*pageBytes); err != syscall.EINVAL {
		t.Errorf("past its end: %v", err)
	}
	refused(p, b, ioGemClose, GemClose{Handle: h.Handle}, syscall.EINVAL)

	fd := must(p, a, ioPrimeHandleToFd, PrimeHandle{Handle: h.Handle, Flags: Cloexec | Rdwr}).Fd
	bh := must(p, b, ioPrimeFdToHandle, PrimeHandle{Fd: fd}).Handle
	if again := must(p, b, ioPrimeFdToHandle, PrimeHandle{Fd: fd}).Handle; again != bh {
		t.Errorf("a second import has handle %d, the first %d", again, bh)
	}
	if m, err := b.MapBuffer(off, pageBytes); err != nil || m != mem {
		t.Errorf("the importer maps %v, %v", m, err)
	}
	if n, _ := p.fds[fd].(*DmaBuf).Seek(0, 2); n != pageBytes {
		t.Errorf("the descriptor's size is %d", n)
	}
	a.Close()
	b.Close()
	if mem.(*fakeMem).released {
		t.Error("freed while a descriptor has it")
	}
	p.fds[fd].(*DmaBuf).Close()
	if !mem.(*fakeMem).released || drv.forgot != 1 {
		t.Errorf("not freed with its last user (driver told %d times)", drv.forgot)
	}
}

func TestGlobalNames(t *testing.T) {
	d, _, p, _ := newCard(t)
	a := d.open(false)
	h := must(p, a, ioModeCreateDumb, ModeCreateDumb{Width: 64, Height: 64, Bpp: 32}).Handle
	name := must(p, a, ioGemFlink, GemFlink{Handle: h}).Name
	if o := must(p, a, ioGemOpen, GemOpen{Name: name}); o.Handle != h || o.Size != 64*64*4 {
		t.Errorf("opened as %+v", o)
	}
	must(p, a, ioGemClose, GemClose{Handle: h})
	refused(p, a, ioGemOpen, GemOpen{Name: name}, syscall.ENOENT)
}

func TestFramebufferChecks(t *testing.T) {
	d, _, p, _ := newCard(t)
	c := d.open(false)
	h := must(p, c, ioModeCreateDumb, ModeCreateDumb{Width: 64, Height: 64, Bpp: 32})
	good := ModeFbCmd2{Width: 64, Height: 64, Pixel_format: FormatXrgb8888}
	good.Handles[0], good.Pitches[0] = h.Handle, h.Pitch
	for name, spoil := range map[string]func(*ModeFbCmd2){
		"too high":       func(q *ModeFbCmd2) { q.Height = 65 },
		"short rows":     func(q *ModeFbCmd2) { q.Pitches[0] = 100 },
		"past the end":   func(q *ModeFbCmd2) { q.Offsets[0] = 4 },
		"unknown format": func(q *ModeFbCmd2) { q.Pixel_format = FormatC8 },
		"tiled":          func(q *ModeFbCmd2) { q.Flags, q.Modifier[0] = ModeFbModifiers, 1<<56|1 },
		"second plane":   func(q *ModeFbCmd2) { q.Handles[1] = h.Handle },
	} {
		q := good
		spoil(&q)
		if err := ask(p, c, ioModeAddfb2, &q); err != syscall.EINVAL {
			t.Errorf("%s: %v", name, err)
		}
	}
	id := must(p, c, ioModeAddfb2, good).Fb_id
	if q := must(p, c, ioModeGetfb, ModeFbCmd{Id: id}); q.Handle != h.Handle || q.Depth != 24 || q.Bpp != 32 {
		t.Errorf("GETFB: %+v", q)
	}
	must(p, c, ioModeRmfb, id)
	refused(p, c, ioModeRmfb, id, syscall.ENOENT)
}

// An older libdrm's shorter struct is answered in its own length.
func TestShorterStruct(t *testing.T) {
	d, _, p, _ := newCard(t)
	c := d.open(false)
	h := must(p, c, ioSyncobjCreate, SyncobjCreate{Flags: SyncobjCreateSignaled}).Handle
	q := SyncobjWait{Handles: array(p, h), Count_handles: 1, Deadline_nsec: 1}
	va := array(p, q)
	const without = ioSyncobjWait&^(0x3FFF<<16) | 32<<16
	copy(p.mem[va+32:], bytes.Repeat([]byte{0xAA}, 8))
	if _, err := c.IoctlFor(without, va, p); err != nil {
		t.Fatal(err)
	}
	if p.mem[va+32] != 0xAA {
		t.Error("wrote past the program's struct")
	}
}

func TestSysfs(t *testing.T) {
	d, _, _, _ := newCard(t)
	tree := sysFake{}
	if err := d.ShowIn(tree); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"devices/pci0000:00/0000:00:02.0/vendor":                           "0x8086\n",
		"dev/char/226:0":                                                   "-> ../../devices/pci0000:00/0000:00:02.0/drm/card0",
		"dev/char/226:128":                                                 "-> ../../devices/pci0000:00/0000:00:02.0/drm/renderD128",
		"devices/pci0000:00/0000:00:02.0/drm/card0/device":                 "-> ../../../../../devices/pci0000:00/0000:00:02.0",
		"devices/pci0000:00/0000:00:02.0/drm/card0/card0-Virtual-1/status": "connected\n",
	} {
		if tree[name] != want {
			t.Errorf("%s is %q, want %q", name, tree[name], want)
		}
	}
	if !strings.Contains(tree["devices/pci0000:00/0000:00:02.0/uevent"], "PCI_SLOT_NAME=0000:00:02.0\n") {
		t.Error("no PCI_SLOT_NAME")
	}
}
