// Package v4l2 is /dev/video0 (W60-S07): Video4Linux's capture calls as
// Linux's uvcvideo answers them, over a Camera, which is a USB webcam's
// driver (kernel/usb/video.go). It serves what programs use: the formats,
// sizes and rates a camera has, its controls, mmap'ed buffers and poll. A
// picture is passed on as the camera made it, MJPEG included; nothing here
// decodes one. Several programs may open a camera and ask about it; the
// one that sets a format or asks for buffers has it until it lets go. It
// never touches a program's memory but through the copy functions it is
// given. Numbers and layouts: <linux/videodev2.h>, layout.go.
// Docs: docs/man/man4/video.4, docs/04-plan/waves/WAVE-60-chat-and-calls.md.
package v4l2

import (
	"io"
	"io/fs"
	"strconv"
	"sync"
	"syscall"
	"time"
	_ "unsafe" // go:linkname

	"burrow/kernel/fs/devfs"
)

// DevMode: a camera is for root and the camera group (cmd/kernel/initrd.go).
const DevMode = 0o660

// Format is a way the camera codes its pictures.
type Format struct {
	FourCC     uint32 // as V4L2 spells it
	Name       string
	Compressed bool
	RowBytes   int // bytes of a pixel, in a row; 0 when compressed
	Sizes      []Size
}

// Size is a picture's size and what goes with it. Rates are the times
// between two pictures the camera offers, in 100 ns, shortest first.
type Size struct {
	Width, Height int
	Bytes         int // the most a picture takes
	Rates         []uint32
	Default       uint32
}

// Mode is what a camera is told to send.
type Mode struct {
	Format, Size int // indexes
	Rate         uint32
}

// Control is a setting of the camera's.
type Control struct {
	ID             uint32
	Name           string
	Min, Max, Step int32
	Default        int32
	Boolean        bool
	Menu           []string // its values by name
}

// Camera is what the device needs of a driver. Start calls got with each
// whole picture, and when it began (Now), until Stop returns; got copies it
// and never waits.
type Camera interface {
	Name() string
	Where() string // the bus and the place on it
	Formats() []Format
	Start(m Mode, got func(picture []byte, when time.Duration)) error
	Stop()
	Controls() []Control
	Get(id uint32) (int32, error)
	Set(id uint32, value int32) error
}

// Memory is what a buffer is made of: the programs' own kind of shared
// memory, which outlives the device's use of it while it is mapped.
type Memory interface {
	WriteAt(b []byte, off int64) (int, error)
	Release()
}

// NewMemory makes one of n bytes; the kernel sets it (proc's), tests theirs.
var NewMemory func(n int64) (Memory, error)

// Registrar is where device files are made and taken away (devfs.FS).
type Registrar interface {
	Register(name string, d devfs.Device, perm fs.FileMode) error
	Unregister(name string) error
}

// Device is one camera's device file.
type Device struct {
	cam  Camera
	mode Mode // of the formats' lists

	mu      sync.Mutex
	handles map[*handle]bool // the open ones
	owner   *handle          // has set a format or asked for buffers
	gone    bool
	number  int
}

var (
	numbersMu sync.Mutex
	numbers   = map[int]*Device{}
)

// Add makes the next free /dev/videoN for cam and returns its name and
// what takes it away when the camera has gone.
func Add(dev Registrar, cam Camera) (string, func(), error) {
	numbersMu.Lock()
	defer numbersMu.Unlock()
	n := 0
	for numbers[n] != nil {
		n++
	}
	d := New(cam)
	d.number = n
	name := "video" + strconv.Itoa(n)
	if err := dev.Register(name, d, DevMode); err != nil {
		return "", nil, err
	}
	numbers[n] = d
	d.showLocked(n) // /sys only says that it is there
	return name, func() {
		dev.Unregister(name)
		d.remove()
		numbersMu.Lock()
		d.hideLocked(n)
		delete(numbers, n)
		numbersMu.Unlock()
	}, nil
}

// New is cam's device, set to its first format, size and usual rate.
func New(cam Camera) *Device {
	return &Device{cam: cam, handles: map[*handle]bool{}, mode: Mode{Rate: cam.Formats()[0].Sizes[0].Default}}
}

// Open gives each open file its own handle (devfs.Opener).
func (d *Device) Open() (devfs.Device, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.gone {
		return nil, syscall.ENODEV
	}
	h := &handle{d: d, changed: make(chan struct{}), priority: priorityDefault}
	d.handles[h] = true
	return h, nil
}

func (d *Device) Read([]byte) (int, error)  { return 0, io.EOF }
func (d *Device) Write([]byte) (int, error) { return 0, syscall.EINVAL }

// remove ends the camera: whoever streams is woken and told ENODEV.
func (d *Device) remove() {
	d.mu.Lock()
	d.gone = true
	h := d.owner
	d.mu.Unlock()
	if h != nil {
		h.stream.Lock()
		h.halt()
		h.stream.Unlock()
		h.mu.Lock()
		h.wake()
		h.mu.Unlock()
	}
}

func (d *Device) isGone() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.gone }

// claim makes h the one that may change the format and stream.
func (d *Device) claim(h *handle) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.owner != nil && d.owner != h {
		return syscall.EBUSY
	}
	d.owner = h
	return nil
}

func (d *Device) letGo(h *handle) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.handles, h)
	if d.owner == h {
		d.owner = nil
	}
}

func (d *Device) current() Mode { d.mu.Lock(); defer d.mu.Unlock(); return d.mode }

func (d *Device) setMode(m Mode) { d.mu.Lock(); d.mode = m; d.mu.Unlock() }

//go:linkname nanotime runtime.nanotime
func nanotime() int64

// Now is the clock a picture's time is told in: a program's CLOCK_MONOTONIC.
func Now() time.Duration { return time.Duration(nanotime()) }
