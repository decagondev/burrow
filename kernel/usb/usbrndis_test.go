package usb

// usbrndis_test.go: RNDIS against a fake device modelled on Android's
// gadget (W42-S03): its descriptors (an association descriptor, a control
// interface e0.01.03 with CDC's functional descriptors, a data interface
// with 512-byte bulk endpoints) kept as test data, its answers over
// SEND/GET_ENCAPSULATED (a stall when it has none), RESPONSE_AVAILABLE on
// the interrupt endpoint, transfers of several packets, media indications
// and a keepalive of its own; a transfer cut short and one with a bad
// length refused without losing the next; a message that ends on a
// packet's boundary delivered at once.

import (
	"encoding/binary"
	"errors"
	"sync"
	"testing"
	"time"

	"burrow/kernel/netdev"
	"burrow/kernel/usb/rndis"
)

// androidRNDIS is an Android phone's tethering configuration (Linux's
// f_rndis with rndis_wceis set, as Android's kernels build it).
var androidRNDIS = []byte{
	0x09, 0x02, 0x4B, 0x00, 0x02, 0x01, 0x00, 0x80, 0xFA,
	0x08, 0x0B, 0x00, 0x02, 0xE0, 0x01, 0x03, 0x00, // interface association
	0x09, 0x04, 0x00, 0x00, 0x01, 0xE0, 0x01, 0x03, 0x05,
	0x05, 0x24, 0x00, 0x10, 0x01, // header
	0x05, 0x24, 0x01, 0x00, 0x01, // call management
	0x04, 0x24, 0x02, 0x00, // ACM
	0x05, 0x24, 0x06, 0x00, 0x01, // union: data is interface 1
	0x07, 0x05, 0x81, 0x03, 0x08, 0x00, 0x09,
	0x09, 0x04, 0x01, 0x00, 0x02, 0x0A, 0x00, 0x00, 0x07,
	0x07, 0x05, 0x82, 0x02, 0x00, 0x02, 0x00,
	0x07, 0x05, 0x01, 0x02, 0x00, 0x02, 0x00,
}

var responseAvailable = []byte{1, 0, 0, 0, 0, 0, 0, 0}

// fakeRNDIS answers RNDIS's control messages and serves the pipes from
// channels as fakeECM does.
type fakeRNDIS struct {
	mu       sync.Mutex
	pending  [][]byte
	commands [][]byte
	notify   bool // RESPONSE_AVAILABLE after each answer
	filter   uint32
	rx       chan transfer
	tx       chan []byte
	notes    chan []byte
}

func newFakeRNDIS() *fakeRNDIS {
	return &fakeRNDIS{notify: true, rx: make(chan transfer, 8), tx: make(chan []byte, 256), notes: make(chan []byte, 16)}
}

func u32(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }

func done(typ, n, id, status uint32) []byte {
	b := make([]byte, n)
	copy(b, u32(typ))
	copy(b[4:], u32(n))
	copy(b[8:], u32(id))
	copy(b[12:], u32(status))
	return b
}

func (f *fakeRNDIS) answer(cmd []byte) []byte {
	typ, id := binary.LittleEndian.Uint32(cmd), binary.LittleEndian.Uint32(cmd[8:])
	switch typ {
	case rndis.MsgInit:
		b := done(rndis.MsgInitDone, 52, id, 0)
		copy(b[16:], u32(1))
		copy(b[32:], u32(10))   // packets a transfer
		copy(b[36:], u32(9440)) // bytes a transfer
		copy(b[40:], u32(3))
		return b
	case rndis.MsgQuery:
		var v []byte
		switch binary.LittleEndian.Uint32(cmd[12:]) {
		case rndis.OIDPermanentAddr:
			v = []byte{0x02, 0x11, 0x22, 0x33, 0x44, 0x55}
		case rndis.OIDMaxFrameSize:
			v = u32(1500)
		case rndis.OIDMediaConnect:
			v = u32(0)
		default:
			return done(rndis.MsgQueryDone, 24, id, 0xC00000BB)
		}
		b := done(rndis.MsgQueryDone, 24, id, 0)
		copy(b[16:], u32(uint32(len(v))))
		copy(b[20:], u32(16))
		b = append(b, v...)
		copy(b[4:], u32(uint32(len(b))))
		return b
	case rndis.MsgSet:
		f.filter = binary.LittleEndian.Uint32(cmd[28:])
		return done(rndis.MsgSetDone, 16, id, 0)
	}
	return nil
}

// say queues a message from the device and says so.
func (f *fakeRNDIS) say(b []byte) {
	f.mu.Lock()
	f.pending = append(f.pending, b)
	notify := f.notify
	f.mu.Unlock()
	if notify {
		f.notes <- responseAvailable
	}
}

func (f *fakeRNDIS) Control(s Setup, data []byte) (int, error) {
	switch s.Request {
	case reqSendEncapsulated:
		f.mu.Lock()
		f.commands = append(f.commands, append([]byte(nil), data...))
		f.mu.Unlock()
		if a := f.answer(data); a != nil {
			f.say(a)
		}
		return len(data), nil
	case reqGetEncapsulated:
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.pending) == 0 {
			return 0, ErrStall // Android's gadget: nothing to say
		}
		b := f.pending[0]
		f.pending = f.pending[1:]
		return copy(data, b), nil
	}
	return 0, nil
}

func (f *fakeRNDIS) Open(ep Endpoint) (Pipe, error) {
	switch {
	case ep.Type() == XferInterrupt:
		return pipeFunc(func(b []byte) (int, error) { return copy(b, <-f.notes), nil }), nil
	case ep.In():
		return &packetPipe{rx: f.rx, packet: int(ep.MaxPacket)}, nil
	}
	return pipeFunc(func(b []byte) (int, error) {
		f.tx <- append([]byte(nil), b...)
		return len(b), nil
	}), nil
}

// packetPipe is a bulk IN endpoint as a device and an xHCI make it: the
// device's transfers go out in packets, a short one ends the host's
// transfer, a transfer that fills its last packet is followed by a
// zero-length one (USB 2.0 5.8.3), and a packet larger than the host's
// room is babble.
type packetPipe struct {
	rx     chan transfer
	packet int
	cur    []byte
	have   bool
}

var errBabble = errors.New("babble")

func (p *packetPipe) Transfer(buf []byte) (int, error) {
	got := 0
	for got < len(buf) {
		if !p.have {
			t := <-p.rx
			if t.err != nil {
				return got, t.err
			}
			p.cur, p.have = t.b, true
		}
		n := min(p.packet, len(p.cur))
		if got+n > len(buf) {
			return got, errBabble
		}
		got += copy(buf[got:], p.cur[:n])
		p.cur = p.cur[n:]
		if n < p.packet {
			p.have = false
			return got, nil
		}
		if len(p.cur) == 0 {
			p.have = false // the zero-length packet
			return got, nil
		}
	}
	return got, nil
}

func (f *fakeRNDIS) lastCommand() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.commands[len(f.commands)-1]
}

func openRNDISFake(t *testing.T, f *fakeRNDIS) *Card {
	t.Helper()
	cfg, err := ParseConfig(androidRNDIS)
	if err != nil {
		t.Fatal(err)
	}
	if !IsRNDIS(cfg.Interfaces[0]) || Choose([]Config{cfg}) != 0 {
		t.Fatalf("not RNDIS: %+v", cfg.Interfaces[0])
	}
	c, err := openRNDIS(f, cfg, cfg.Interfaces[0], t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRNDISOpensAsAndroid(t *testing.T) {
	for _, notify := range []bool{true, false} { // a device that never says RESPONSE_AVAILABLE is polled
		f := newFakeRNDIS()
		f.notify = notify
		c := openRNDISFake(t, f)
		if c.MAC() != (netdev.MAC{0x02, 0x11, 0x22, 0x33, 0x44, 0x55}) || c.MTU() != 1500 || !c.LinkUp() || c.Kind != "rndis" {
			t.Fatalf("MAC %v MTU %d link %v", c.MAC(), c.MTU(), c.LinkUp())
		}
		if f.filter != rndisFilter {
			t.Fatalf("packet filter %#x", f.filter)
		}
	}
}

func TestRNDISFramesBothWays(t *testing.T) {
	f := newFakeRNDIS()
	c := openRNDISFake(t, f)
	got := make(chan []byte, 8)
	c.SetReceiver(func(b []byte) { got <- b })
	var batch []byte
	for _, n := range []int{60, 1514, 98} {
		batch = append(batch, rndis.Wrap(make([]byte, n))...)
	}
	f.rx <- transfer{b: append(batch, 0)}
	for _, n := range []int{60, 1514, 98} {
		select {
		case b := <-got:
			if len(b) != n {
				t.Fatalf("frame of %d, want %d", len(b), n)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no frame")
		}
	}
	for _, n := range []int{100, 512 - rndis.PacketHeaderBytes} {
		if err := c.Send(make([]byte, n)); err != nil {
			t.Fatal(err)
		}
		b := <-f.tx
		want := rndis.PacketHeaderBytes + n
		if want%512 == 0 {
			want++
		}
		if len(b) != want || binary.LittleEndian.Uint32(b) != rndis.MsgPacket || binary.LittleEndian.Uint32(b[4:]) != uint32(want) ||
			binary.LittleEndian.Uint32(b[12:]) != uint32(n) {
			t.Fatalf("sent %d bytes for %d: % x", len(b), n, b[:16])
		}
	}
}

func TestRNDISBadTransfersDropped(t *testing.T) {
	f := newFakeRNDIS()
	c := openRNDISFake(t, f)
	got := make(chan []byte, 8)
	c.SetReceiver(func(b []byte) { got <- b })
	whole := rndis.Wrap(make([]byte, 600))
	f.rx <- transfer{b: whole[:300]} // the device reset in the middle of a transfer
	bad := rndis.Wrap(make([]byte, 60))
	binary.LittleEndian.PutUint32(bad[12:], 4000) // a length past the packet
	f.rx <- transfer{b: append(rndis.Wrap(make([]byte, 70)), bad...)}
	f.rx <- transfer{b: rndis.Wrap(make([]byte, 80))}
	for _, n := range []int{70, 80} {
		select {
		case b := <-got:
			if len(b) != n {
				t.Fatalf("frame of %d, want %d", len(b), n)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no frame after a bad transfer")
		}
	}
	if d := c.Stats().RxDropped; d != 2 {
		t.Fatalf("dropped %d, want 2", d)
	}
}

func TestRNDISLinkAndKeepalive(t *testing.T) {
	f := newFakeRNDIS()
	c := openRNDISFake(t, f)
	ind := func(status uint32) []byte {
		b := done(rndis.MsgIndicate, 20, status, 0)
		return b
	}
	f.say(ind(rndis.StatusMediaDisconn))
	waitFor(t, func() bool { return !c.LinkUp() })
	f.say(done(rndis.MsgKeepalive, 12, 99, 0)[:12])
	waitFor(t, func() bool {
		b := f.lastCommand()
		return binary.LittleEndian.Uint32(b) == rndis.MsgKeepDone && binary.LittleEndian.Uint32(b[8:]) == 99
	})
	f.say(ind(rndis.StatusMediaConnect))
	waitFor(t, c.LinkUp)
}

func TestRNDISMessageOnAPacketBoundary(t *testing.T) {
	f := newFakeRNDIS()
	c := openRNDISFake(t, f)
	got := make(chan []byte, 8)
	c.SetReceiver(func(b []byte) { got <- b })
	for _, n := range []int{512 - rndis.PacketHeaderBytes, 1024 - rndis.PacketHeaderBytes, 1514} {
		f.rx <- transfer{b: rndis.Wrap(make([]byte, n))}
		select {
		case b := <-got:
			if len(b) != n {
				t.Fatalf("frame of %d, want %d", len(b), n)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("a frame of %d waited for the next", n)
		}
	}
}
