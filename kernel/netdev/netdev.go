// Package netdev is where network cards meet what uses them (W17-S01): a
// driver registers its card as a Device under a name (eth0, ...), and the
// network stack (W17-S02) or a boot check finds it there; since W42-S02 a
// card may go (Unregister) and the stack watches (Watch). Frames are whole
// Ethernet frames without the CRC, which the card adds and strips. Never
// imports a driver: drivers import it. Docs:
// docs/04-plan/waves/WAVE-17-networking.md.
package netdev

import (
	"errors"
	"sort"
	"strconv"
	"sync"
)

// MAC is an Ethernet address.
type MAC [6]byte

// Device is one network card.
type Device interface {
	MAC() MAC
	MTU() int // the largest payload a frame may carry (1500 for Ethernet)
	LinkUp() bool
	// Send queues one frame; ErrBusy means the card's queue is full for now.
	// It never blocks and may be called from any goroutine.
	Send(frame []byte) error
	// SetReceiver installs the function every received frame goes to (nil
	// drops them). It runs on the driver's interrupt goroutine; the frame is
	// the receiver's to keep.
	SetReceiver(func(frame []byte))
	Stats() Stats
}

// Stats counts what a card did since it started.
type Stats struct {
	RxFrames, RxBytes, RxDropped uint64
	TxFrames, TxBytes, TxBusy    uint64
}

// ErrBusy is Send's answer when the transmit queue has no room.
var ErrBusy = errors.New("netdev: transmit queue full")

var (
	mu      sync.Mutex
	devices = map[string]Device{}
)

// Register makes d known as name; a second card with the same name is a
// driver bug.
func Register(name string, d Device) {
	mu.Lock()
	if _, dup := devices[name]; dup {
		mu.Unlock()
		panic("netdev: " + name + " registered twice")
	}
	devices[name] = d
	mu.Unlock()
	tell(Event{Name: name, Dev: d})
}

// RegisterNext registers d as the lowest ethN no card has and returns the
// name. Drivers start in name order and each takes its cards in PCI order,
// so a second card never renames the first (W28-S01, PIT-110).
func RegisterNext(d Device) string {
	mu.Lock()
	name := ""
	for i := 0; name == ""; i++ {
		if n := "eth" + strconv.Itoa(i); devices[n] == nil {
			name = n
		}
	}
	devices[name] = d
	mu.Unlock()
	tell(Event{Name: name, Dev: d})
	return name
}

// Get returns the card registered as name.
func Get(name string) (Device, bool) {
	mu.Lock()
	defer mu.Unlock()
	d, ok := devices[name]
	return d, ok
}

// Names lists the registered cards in order.
func Names() []string {
	mu.Lock()
	defer mu.Unlock()
	names := make([]string, 0, len(devices))
	for n := range devices {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Event is a card registered or gone (W42-S02).
type Event struct {
	Name string
	Dev  Device
	Gone bool
}

var watchers []func(Event)

// Watch adds f to what hears every later Register, RegisterNext and
// Unregister, called on the caller's goroutine after the change: f must
// not block.
func Watch(f func(Event)) {
	mu.Lock()
	watchers = append(watchers, f)
	mu.Unlock()
}

func tell(e Event) {
	mu.Lock()
	ws := watchers
	mu.Unlock()
	for _, f := range ws {
		f(e)
	}
}

// Unregister forgets the card d registered as name (false: name is not
// d's); its driver calls it when the card is gone (a USB card pulled out).
func Unregister(name string, d Device) bool {
	mu.Lock()
	if devices[name] != d {
		mu.Unlock()
		return false
	}
	delete(devices, name)
	mu.Unlock()
	tell(Event{Name: name, Dev: d, Gone: true})
	return true
}

// BusOf is the bus a card says it is on ("usb"), or "" when it does not
// say (a PCI card). The stack routes through a card on USB only when no
// other has a link (W42-S02).
func BusOf(d Device) string {
	if b, ok := d.(interface{ Bus() string }); ok {
		return b.Bus()
	}
	return ""
}
