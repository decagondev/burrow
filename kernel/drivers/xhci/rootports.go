// rootports.go - the root hub's ports powered and watched (BUG-0078).
//
// A controller with port power control (HCCPARAMS1.PPC, every Intel xHCI)
// leaves its ports unpowered after the reset; a device never connects to
// an unpowered port, and start scanned only ports that were already
// connected, so a ThinkCentre E73 found nothing: no keyboard, no stick.
// QEMU's ports are powered from the start. And the root ports' change
// events (PortHint) had no reader, so a device that connected after the
// scan was never seen.
//
// Now start powers every port, waits for the devices to connect (USB 2.0
// §7.1.7.3's 100 ms debounce after power-good), attaches what is there (the
// boot stick before the disks are mounted), and a goroutine attaches what
// connects later: on a port change event, or by polling, in case the
// controller's interrupts never arrive.
// RULE: attach a port once while it stays connected; never block the
// interrupt handler (PortHint never blocks it).
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0078).
package xhci

import "time"

const (
	connectDebounce = 100 * time.Millisecond // USB 2.0 §7.1.7.3, TATTDB
	connectWait     = time.Second            // devices still arriving after power-on
	portPoll        = 250 * time.Millisecond // the watcher's fallback when events do not come
)

// powerPorts powers every unpowered root port and says how many it powered.
func (h *Controller) powerPorts() int {
	n := 0
	for port := 1; port <= h.Ports; port++ {
		if h.portsc(port)&portPP == 0 {
			h.portWrite(port, portPP, 0)
			n++
		}
	}
	return n
}

// settle waits for devices on newly powered ports: power-good and the
// debounce, then until no port's connect status has changed for a debounce
// period, at most connectWait.
func (h *Controller) settle(powered int) {
	if powered == 0 {
		return
	}
	time.Sleep(powerSettle + connectDebounce)
	deadline := time.Now().Add(connectWait)
	for time.Now().Before(deadline) {
		changed := false
		for port := 1; port <= h.Ports; port++ {
			if sc := h.portsc(port); sc&portCSC != 0 {
				h.portWrite(port, 0, portCSC)
				changed = true
			}
		}
		if !changed {
			return
		}
		time.Sleep(connectDebounce)
	}
}

// rootPorts attaches each connected root port once, and forgets a port
// whose device went away so a new one is attached.
type rootPorts struct {
	h        *Controller
	attach   func(port int)
	detached func(port int)
	attached map[int]bool
}

func (r *rootPorts) check(port int) {
	if port < 1 || port > r.h.Ports {
		return
	}
	connected := r.h.Connected(port)
	switch {
	case connected && !r.attached[port]:
		r.attached[port] = true
		r.attach(port)
	case !connected && r.attached[port]:
		r.attached[port] = false
		r.detached(port)
	}
}

func (r *rootPorts) scan() {
	for port := 1; port <= r.h.Ports; port++ {
		r.check(port)
	}
}

// watch runs for good: a port change event checks that port, and every
// portPoll all of them.
func (r *rootPorts) watch() {
	tick := time.NewTicker(portPoll)
	defer tick.Stop()
	for {
		select {
		case port := <-r.h.PortHint:
			r.check(port)
		case <-tick.C:
			r.scan()
		}
	}
}
