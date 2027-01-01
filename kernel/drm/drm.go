// Package drm is Linux's DRM interface (W61-S03, ADR-0023): /dev/dri/cardN
// and renderDN as libdrm, Mesa and Xorg know them. It keeps what every
// graphics device has in common: who may draw, buffers and their shared
// descriptors, fences and sync objects, and screens with their planes,
// properties and page flips. A Driver supplies the hardware: the firmware's
// framebuffer (drivers/fwdrm), virtio-gpu (drivers/virtiogpu), Intel.
// Programs see Linux's requests and errors, never ours. It never touches a
// device itself, and never lets one program name another's buffers except
// through a descriptor or name it was given.
// Docs: docs/03-decisions/ADR-0023-drm.md.
package drm

import (
	"fmt"
	"sync"
	"syscall"

	"burrow/kernel/fs/devfs"
)

const (
	major       = 226 // kernel/fs/devfs/numbers.go
	renderMinor = 128 // renderD128 goes with card0
	pageBytes   = 4096
)

// Info is what a driver says about itself and its device.
type Info struct {
	Name, Desc, Date string
	Version          [3]int32
	Unique           string // the bus id: "pci:0000:00:02.0"
	Bus              Bus
	Render           bool // it has a render node
	PreferShadow     bool // reading its buffers is slow, or drawing in them not seen
	Cursor           [2]int
	Modifiers        bool // ADDFB2 takes modifiers
	Console          bool // the text console is on its screen
	Hotspot          bool // the cursor is drawn by someone who wants its hot spot (a virtual machine's screen)
}

// Driver is one graphics device.
type Driver interface {
	Info() Info
	// Outputs are its screens, in order; none for a device that only renders.
	Outputs() []Output
	// Prepare makes o usable by the device (a dumb buffer of this size was
	// just made, or one is to be shown); Forget undoes it, for the last time.
	Prepare(o *Object, fb *ModeFbCmd2) error
	Forget(o *Object)
}

// Sessions is a Driver that keeps something for each program: a context of
// the device's, in which its work runs.
type Sessions interface{ NewSession(c *Client) Session }

// Session is a client's. Opened is told of each buffer the client gets a
// handle for (an error refuses it), Closed when it has none any more, and
// Close at the end, without Closed for what is left.
type Session interface {
	Opened(o *Object) error
	Closed(o *Object)
	Close()
}

// Memory is a buffer's pages (proc.DeviceBuffer): zeroed when made, kept
// while a program maps them even after Release.
type Memory interface {
	ReadAt(p []byte, off int64) (int, error)
	WriteAt(p []byte, off int64) (int, error)
	Frames() ([]uint64, error) // every page's physical address, allocated now
	Release()
}

// NewMemory makes one; the kernel sets it before any program runs.
var NewMemory func(bytes int64) (Memory, error)

// Device is a card and its render node.
type Device struct {
	drv   Driver
	info  Info
	minor int
	hold  func(held bool) // the text console stands aside while it is true
	Log   func(string)    // where a failed Show is told of; may be nil

	mu      sync.Mutex // everything below, and each client's handles
	clients map[*Client]bool
	master  *Client
	leaving bool    // the master is being let go
	shown   *Client // the master that last set a screen: the console is away
	magics  map[uint32]*Client
	magic   uint32
	names   map[uint32]*Object // GEM_FLINK
	name    uint32
	offsets map[uint64]*Object // what mmap's offset means, by page
	offset  uint64
	kms     kms
}

// New makes a device of drv as card<minor>; hold(true) is called when a
// program takes its screens and hold(false) when they are free again.
func New(drv Driver, minor int, hold func(held bool)) *Device {
	if hold == nil {
		hold = func(bool) {}
	}
	d := &Device{drv: drv, info: drv.Info(), minor: minor, hold: hold,
		clients: map[*Client]bool{}, magics: map[uint32]*Client{}, names: map[uint32]*Object{},
		offsets: map[uint64]*Object{}, offset: firstOffset}
	d.kms.init(d, drv.Outputs())
	return d
}

// Register puts its nodes into dev.
func (d *Device) Register(dev *devfs.FS) error {
	if err := dev.Register(d.CardName(), cardNode{d}, 0o660); err != nil {
		return err
	}
	if !d.info.Render {
		return nil
	}
	return dev.Register(d.RenderName(), renderNode{d}, 0o660)
}

func (d *Device) CardName() string   { return fmt.Sprintf("dri/card%d", d.minor) }
func (d *Device) RenderName() string { return fmt.Sprintf("dri/renderD%d", renderMinor+d.minor) }

// Driver is the one that drives it.
func (d *Device) Driver() Driver { return d.drv }

// Info is the driver's.
func (d *Device) Info() Info { return d.info }

type cardNode struct{ d *Device }

func (n cardNode) Read([]byte) (int, error)    { return 0, syscall.EAGAIN }
func (n cardNode) Write([]byte) (int, error)   { return 0, syscall.EINVAL }
func (n cardNode) Open() (devfs.Device, error) { return n.d.open(false), nil }

type renderNode struct{ d *Device }

func (n renderNode) Read([]byte) (int, error)    { return 0, syscall.EAGAIN }
func (n renderNode) Write([]byte) (int, error)   { return 0, syscall.EINVAL }
func (n renderNode) Open() (devfs.Device, error) { return n.d.open(true), nil }
