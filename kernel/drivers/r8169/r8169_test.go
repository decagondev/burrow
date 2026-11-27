package r8169

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
	"time"

	"burrow/kernel/driver"
	"burrow/kernel/drivers/pci"
	"burrow/kernel/netdev"
)

func start(t *testing.T, phyBus string) (*fakeCard, *NIC) {
	t.Helper()
	c := newFakeCard(phyBus)
	nic, err := New(c, c.mem.page, Models[0])
	if err != nil {
		t.Fatal(err)
	}
	done := driver.Serve(c.irq, func() { nic.Interrupt() })
	t.Cleanup(func() { c.irq.Close(); <-done })
	return c, nic
}

func frame(i int) []byte {
	return []byte(fmt.Sprintf("frame %04d %s", i, bytes.Repeat([]byte{'x'}, 50+i%100)))
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func TestNewSetsUpTheCard(t *testing.T) {
	c, nic := start(t, "mii")
	if got := nic.MAC().String(); got != "00:e0:4c:68:00:01" {
		t.Fatalf("MAC %s", got)
	}
	if nic.XID() != fakeXID || nic.PHY() != "mii" || nic.Driver() != "r8169" {
		t.Errorf("xid %#x, phy %s, driver %s", nic.XID(), nic.PHY(), nic.Driver())
	}
	if !nic.LinkUp() || nic.Link() != "up, 1000 Mb/s full duplex" || nic.MTU() != 1500 {
		t.Errorf("link %q, MTU %d: the powered-down PHY was not started", nic.Link(), nic.MTU())
	}
	if c.R8(regChipCmd) != cmdTxEnb|cmdRxEnb || c.R32(regRxConfig) != rxConfig ||
		c.R32(regTxConfig) != txConfig|fakeXID<<xidShift || c.R16(regIntrMask) != intWanted {
		t.Errorf("ChipCmd %#x RxConfig %#x TxConfig %#x IntrMask %#x",
			c.R8(regChipCmd), c.R32(regRxConfig), c.R32(regTxConfig), c.R16(regIntrMask))
	}
	if c.R32(regMISC)&miscRxDVGated != 0 || c.R16(regCPlusCmd)&cpRxVLAN != 0 || c.R16(regRxMaxSize) != bufBytes {
		t.Error("RXDV gate, VLAN stripping or RxMaxSize left as the firmware had them")
	}
	if c.locked || c.R8(regCfg9346) != cfgLock || c.R32(regMAR0) != ^uint32(0) || c.R32(regMAR0+4) != ^uint32(0) {
		t.Error("descriptor addresses written locked, Cfg9346 left open, or multicast not accepted")
	}
	if c.R32(regTxDescHi) == 0 || c.R32(regRxDescHi) == 0 {
		t.Error("the rings' high address halves are not set")
	}
	var _ netdev.Device = nic
}

// TestPHYOverOCP: an 8168G or later answers only through the OCP window.
func TestPHYOverOCP(t *testing.T) {
	_, nic := start(t, "ocp")
	if nic.PHY() != "ocp" || !nic.LinkUp() {
		t.Errorf("phy %s, link %s", nic.PHY(), nic.Link())
	}
}

// TestNoPHYStillStarts: a PHY that answers neither way leaves the link as
// the firmware had it; the rings still run.
func TestNoPHYStillStarts(t *testing.T) {
	c, nic := start(t, "")
	if nic.PHY() != "none" || nic.LinkUp() || nic.Link() != "down" {
		t.Errorf("phy %s, link %s", nic.PHY(), nic.Link())
	}
	if err := nic.Send(frame(1)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a frame sent", func() bool { return len(c.sentFrames()) == 1 })
}

func TestFramesMoveBothWays(t *testing.T) {
	c, nic := start(t, "mii")
	got := make(chan []byte, 1)
	nic.SetReceiver(func(f []byte) { got <- f })
	if !c.deliver(frame(7), false) {
		t.Fatal("no receive descriptor")
	}
	select {
	case f := <-got:
		if !bytes.Equal(f, frame(7)) {
			t.Errorf("received %q: the CRC not cut off?", f)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nothing received")
	}
	if err := nic.Send([]byte("short")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a frame sent", func() bool { return len(c.sentFrames()) == 1 })
	want := append([]byte("short"), make([]byte, minFrame-5)...)
	if s := c.sentFrames()[0]; !bytes.Equal(s, want) {
		t.Errorf("a short frame went out as %q, want it padded to %d", s, minFrame)
	}
	if err := nic.Send(make([]byte, maxFrame+1)); err == nil {
		t.Error("an oversized frame was queued")
	}
}

func TestReceiveWrapsAndDropsBadFrames(t *testing.T) {
	c, nic := start(t, "mii")
	got := make(chan []byte, 8)
	nic.SetReceiver(func(f []byte) { got <- f })
	const count = 3*RingEntries + 5
	for i := 0; i < count; i++ {
		bad := i%10 == 3
		if !c.deliver(frame(i), bad) {
			t.Fatalf("frame %d: no receive descriptor", i)
		}
		if bad {
			eventually(t, "a bad frame dropped", func() bool { return nic.Stats().RxDropped == uint64(i/10+1) })
			continue
		}
		select {
		case f := <-got:
			if !bytes.Equal(f, frame(i)) {
				t.Fatalf("frame %d is %q", i, f)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("frame %d not received", i)
		}
	}
}

func TestSendWrapsAroundTheRing(t *testing.T) {
	c, nic := start(t, "mii")
	const count = 3*RingEntries + 5
	for i := 0; i < count; i++ {
		if err := nic.Send(frame(i)); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
	}
	sent := c.sentFrames()
	if len(sent) != count {
		t.Fatalf("the card sent %d frames, want %d", len(sent), count)
	}
	for i, f := range sent {
		if !bytes.Equal(f, frame(i)) {
			t.Fatalf("frame %d is %q", i, f)
		}
	}
	if s := nic.Stats(); s.TxFrames != count || s.TxBusy != 0 {
		t.Fatalf("stats %+v", s)
	}
}

func TestSendFullRingIsBusyUntilTheCardCatchesUp(t *testing.T) {
	c, nic := start(t, "mii")
	c.mu.Lock()
	c.stalled = true
	c.mu.Unlock()
	for i := 0; i < RingEntries-1; i++ {
		if err := nic.Send(frame(i)); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
	}
	if err := nic.Send(frame(99)); !errors.Is(err, netdev.ErrBusy) {
		t.Fatalf("a full ring answered %v", err)
	}
	c.unstall()
	if err := nic.Send(frame(100)); err != nil {
		t.Fatalf("after the card caught up: %v", err)
	}
	if got := len(c.sentFrames()); got != RingEntries {
		t.Fatalf("sent %d, want %d", got, RingEntries)
	}
}

// TestInterruptOnASharedLine: a quiet card says the interrupt was not its.
func TestInterruptOnASharedLine(t *testing.T) {
	c := newFakeCard("mii")
	nic, err := New(c, c.mem.page, Models[0])
	if err != nil {
		t.Fatal(err)
	}
	if nic.Interrupt() {
		t.Error("a card with no cause claimed the interrupt")
	}
	c.mu.Lock()
	c.raise(intLinkChg)
	c.mu.Unlock()
	if !nic.Interrupt() || c.R16(regIntrStatus) != 0 {
		t.Error("a link change was not claimed and cleared")
	}
}

func TestModelsAndBARs(t *testing.T) {
	for _, m := range Models {
		if found, ok := ModelFor(m.Device); !ok || found.Name != m.Name {
			t.Errorf("%s: ModelFor %v %v", m.Name, found, ok)
		}
	}
	if _, ok := ModelFor(0x8139); ok {
		t.Error("ModelFor found the RTL8139, which this driver does not drive")
	}
	pcie := pci.Device{BAR: [6]uint32{0xE001, 0, 0xF7A0_0004, 0x1, 0xF7B0_000C, 0}} // I/O, 64-bit memory, prefetchable
	if got := memBAR(pcie); got != 0x1_F7A0_0000 {
		t.Errorf("an RTL8168's registers at %#x, want BAR 2", got)
	}
	old := pci.Device{BAR: [6]uint32{0xD001, 0xFEB0_0000}}
	if got := memBAR(old); got != 0xFEB0_0000 {
		t.Errorf("an RTL8169's registers at %#x, want BAR 1", got)
	}
	if got := memBAR(pci.Device{BAR: [6]uint32{0xD001}}); got != 0 {
		t.Errorf("no memory BAR gave %#x", got)
	}
}
