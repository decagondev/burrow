package xhci

import "testing"

// BUG-0078: an Intel xHCI's root ports are unpowered after its reset, and
// nothing connects until they are powered; a device that connects later
// must be attached too, and one that leaves must be attachable again.
func TestBug0078RootPortsPoweredAndWatched(t *testing.T) {
	const opBase = 0x20
	regs := make(mmio, opBase+opPorts+portStride*4+16)
	h := &Controller{r: regs, opBase: opBase, Ports: 4, PortHint: make(chan int, 4)}
	sc := func(port int) uint32 { return regs.R32(opBase + opPorts + portStride*uint32(port-1)) }
	set := func(port int, v uint32) { regs.W32(opBase+opPorts+portStride*uint32(port-1), v) }
	set(2, portPP) // already powered, as QEMU's are
	if n := h.powerPorts(); n != 3 {
		t.Fatalf("powered %d ports, want 3", n)
	}
	for port := 1; port <= 4; port++ {
		if sc(port)&portPP == 0 {
			t.Fatalf("port %d unpowered", port)
		}
	}
	var got []int
	gone := 0
	r := &rootPorts{h: h, attach: func(p int) { got = append(got, p) }, detached: func(int) { gone++ },
		attached: map[int]bool{}}
	set(3, portPP|portCCS)
	r.scan()
	r.scan()               // still connected: not attached twice
	set(1, portPP|portCCS) // a keyboard that connects late
	r.check(1)
	set(3, portPP) // the stick pulled
	r.scan()
	set(3, portPP|portCCS) // and another plugged in
	r.check(3)
	r.check(9) // a port the controller does not have
	if len(got) != 3 || got[0] != 3 || got[1] != 1 || got[2] != 3 || gone != 1 {
		t.Fatalf("attached %v, detached %d", got, gone)
	}
}
