package usb

// usbncm_test.go: CDC-NCM against a fake device modelled on Linux's
// f_ncm gadget, which Android phones use for NCM tethering (W42-S04): its
// descriptors kept as test data, the set-up in NCM 1.0 §7.2's order (data
// setting 0, NTB parameters, input size, NTB16, then the data setting),
// blocks of several frames received and a bad one dropped, frames queued
// together sent in one block, full frames two to a page, and a device
// without 16-bit blocks refused. No QEMU device speaks NCM; the boot
// proof waits for a phone (S07).

import (
	"encoding/binary"
	"sync"
	"testing"
	"time"

	"burrow/kernel/netdev"
	"burrow/kernel/usb/ncm"
)

// phoneNCM is f_ncm's configuration: an association descriptor, the
// communications interface with header, union, Ethernet and NCM
// descriptors (filter and CRC mode capabilities) and an interrupt
// endpoint, and a data interface whose setting 1 has 512-byte bulk
// endpoints.
var phoneNCM = []byte{
	0x09, 0x02, 0x5E, 0x00, 0x02, 0x01, 0x00, 0x80, 0xFA,
	0x08, 0x0B, 0x00, 0x02, 0x02, 0x0D, 0x00, 0x00,
	0x09, 0x04, 0x00, 0x00, 0x01, 0x02, 0x0D, 0x00, 0x00,
	0x05, 0x24, 0x00, 0x10, 0x01,
	0x05, 0x24, 0x06, 0x00, 0x01,
	0x0D, 0x24, 0x0F, 0x03, 0x00, 0x00, 0x00, 0x00, 0xEA, 0x05, 0x00, 0x00, 0x00,
	0x06, 0x24, 0x1A, 0x00, 0x01, 0x11,
	0x07, 0x05, 0x81, 0x03, 0x10, 0x00, 0x09,
	0x09, 0x04, 0x01, 0x00, 0x00, 0x0A, 0x00, 0x01, 0x00,
	0x09, 0x04, 0x01, 0x01, 0x02, 0x0A, 0x00, 0x01, 0x00,
	0x07, 0x05, 0x82, 0x02, 0x00, 0x02, 0x00,
	0x07, 0x05, 0x01, 0x02, 0x00, 0x02, 0x00,
}

// ncmParams is f_ncm's GET_NTB_PARAMETERS answer (16 KiB blocks, NTB16
// and NTB32, divisor 4, alignment 4).
func ncmParams() []byte {
	b := make([]byte, ncm.ParamsBytes)
	binary.LittleEndian.PutUint16(b, ncm.ParamsBytes)
	binary.LittleEndian.PutUint16(b[2:], ncm.FormatNTB16|ncm.FormatNTB32)
	binary.LittleEndian.PutUint32(b[4:], 16384)
	binary.LittleEndian.PutUint16(b[8:], 4)
	binary.LittleEndian.PutUint16(b[12:], 4)
	binary.LittleEndian.PutUint32(b[16:], 16384)
	binary.LittleEndian.PutUint16(b[20:], 4)
	binary.LittleEndian.PutUint16(b[24:], 4)
	return b
}

type ncmRequest struct {
	s    Setup
	data []byte
}

type fakeNCM struct {
	mu       sync.Mutex
	params   []byte
	requests []ncmRequest
	rx       chan transfer
	tx       chan []byte
	gate     chan struct{} // when set, each OUT transfer says so on arrived and waits for it
	arrived  chan struct{}
	notes    chan []byte
}

func newFakeNCM() *fakeNCM {
	return &fakeNCM{params: ncmParams(), rx: make(chan transfer, 8), tx: make(chan []byte, 256), notes: make(chan []byte, 4)}
}

func (f *fakeNCM) Control(s Setup, data []byte) (int, error) {
	f.mu.Lock()
	f.requests = append(f.requests, ncmRequest{s, append([]byte(nil), data...)})
	f.mu.Unlock()
	switch s.Request {
	case ReqGetDescriptor:
		b := []byte{26, DescString}
		for _, ch := range "0a1b2c3d4e5f" {
			b = append(b, byte(ch), 0)
		}
		return copy(data, b), nil
	case reqGetNTBParameters:
		return copy(data, f.params), nil
	}
	return len(data), nil
}

func (f *fakeNCM) Open(ep Endpoint) (Pipe, error) {
	switch {
	case ep.Type() == XferInterrupt:
		return pipeFunc(func(b []byte) (int, error) { return copy(b, <-f.notes), nil }), nil
	case ep.In():
		return &packetPipe{rx: f.rx, packet: int(ep.MaxPacket)}, nil
	}
	return pipeFunc(func(b []byte) (int, error) {
		if f.gate != nil {
			f.arrived <- struct{}{}
			<-f.gate
		}
		f.tx <- append([]byte(nil), b...)
		return len(b), nil
	}), nil
}

// order is the requests' numbers with SET_INTERFACE's setting.
func (f *fakeNCM) order() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []int
	for _, r := range f.requests {
		switch r.s.Request {
		case ReqGetDescriptor:
		case ReqSetInterface:
			out = append(out, 0x100+int(r.s.Value))
		default:
			out = append(out, int(r.s.Request))
		}
	}
	return out
}

func (f *fakeNCM) request(req uint8) (ncmRequest, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requests {
		if r.s.Request == req {
			return r, true
		}
	}
	return ncmRequest{}, false
}

func openNCMFake(t *testing.T, f *fakeNCM, desc []byte) (*Card, error) {
	t.Helper()
	cfg, err := ParseConfig(desc)
	if err != nil {
		t.Fatal(err)
	}
	if Choose([]Config{cfg}) != 0 || IsRNDIS(cfg.Interfaces[0]) {
		t.Fatal("chosen wrongly")
	}
	return openNCM(f, cfg, cfg.Interfaces[0], t.Logf)
}

func TestNCMOpensInOrder(t *testing.T) {
	f := newFakeNCM()
	c, err := openNCMFake(t, f, phoneNCM)
	if err != nil {
		t.Fatal(err)
	}
	if c.MAC() != (netdev.MAC{0x0a, 0x1b, 0x2c, 0x3d, 0x4e, 0x5f}) || c.MTU() != 1500 || c.Kind != "cdc-ncm" {
		t.Fatalf("MAC %v MTU %d", c.MAC(), c.MTU())
	}
	want := []int{0x100, reqGetNTBParameters, reqSetNTBInputSize, reqSetNTBFormat, reqSetPacketFilter, 0x101}
	if got := f.order(); len(got) != len(want) || func() bool {
		for i := range want {
			if got[i] != want[i] {
				return true
			}
		}
		return false
	}() {
		t.Fatalf("requests %#x, want %#x", got, want)
	}
	r, _ := f.request(reqSetNTBInputSize)
	if len(r.data) != 4 || binary.LittleEndian.Uint32(r.data) != ncmBlockBytes {
		t.Fatalf("input size % x", r.data)
	}
}

func TestNCMOptionalRequests(t *testing.T) {
	desc := append([]byte(nil), phoneNCM...)
	desc[9+8+9+5+5+13+5] = 0x20 // NCM descriptor: the 8-byte input size, no filter
	f := newFakeNCM()
	binary.LittleEndian.PutUint16(f.params[2:], ncm.FormatNTB16) // and no NTB32
	if _, err := openNCMFake(t, f, desc); err != nil {
		t.Fatal(err)
	}
	if r, _ := f.request(reqSetNTBInputSize); len(r.data) != 8 {
		t.Fatalf("input size % x, want 8 bytes", r.data)
	}
	if _, ok := f.request(reqSetNTBFormat); ok {
		t.Fatal("NTB16 asked of a device with nothing else")
	}
	if _, ok := f.request(reqSetPacketFilter); ok {
		t.Fatal("a filter set on a device without one")
	}
	f = newFakeNCM()
	binary.LittleEndian.PutUint16(f.params[2:], ncm.FormatNTB32)
	if _, err := openNCMFake(t, f, phoneNCM); err == nil {
		t.Fatal("a device without NTB16 accepted")
	}
}

// inBlock is a block from the device holding frames of the sizes given.
func inBlock(t *testing.T, sizes ...int) []byte {
	p, err := ncm.ParseParams(ncmParams())
	if err != nil {
		t.Fatal(err)
	}
	blk := ncm.NewBlock(p, ncmBlockBytes)
	for _, n := range sizes {
		if !blk.Add(make([]byte, n)) {
			t.Fatalf("%d does not fit", n)
		}
	}
	return blk.Bytes(1, 0)
}

func TestNCMReceivesBlocks(t *testing.T) {
	f := newFakeNCM()
	c, err := openNCMFake(t, f, phoneNCM)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan []byte, 8)
	c.SetReceiver(func(b []byte) { got <- b })
	bad := inBlock(t, 70)
	bad[0] = 'X'
	f.rx <- transfer{b: bad}
	f.rx <- transfer{b: inBlock(t, 60, 1514, 98)}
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
	if d := c.Stats().RxDropped; d != 1 {
		t.Fatalf("dropped %d, want 1", d)
	}
}

// sentFrames splits a block the card sent.
func sentFrames(t *testing.T, b []byte) []int {
	t.Helper()
	if len(b) > ncmBlockBytes {
		t.Fatalf("block of %d", len(b))
	}
	var n []int
	if err := ncm.Split(b, func(f []byte) { n = append(n, len(f)) }); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestNCMGathersQueuedFrames(t *testing.T) {
	f := newFakeNCM()
	f.gate, f.arrived = make(chan struct{}), make(chan struct{}, 16)
	c, err := openNCMFake(t, f, phoneNCM)
	if err != nil {
		t.Fatal(err)
	}
	c.Send(make([]byte, 100))
	<-f.arrived // the sender holds it at the gate
	for i := 0; i < 5; i++ {
		c.Send(make([]byte, 60+i))
	}
	for i, n := range []int{1, 5} {
		if i > 0 {
			<-f.arrived
		}
		f.gate <- struct{}{}
		if got := sentFrames(t, <-f.tx); len(got) != n {
			t.Fatalf("a block of %v, want %d frames", got, n)
		}
	}
	for i := 0; i < 6; i++ { // full frames: two to a page
		c.Send(make([]byte, 1514))
	}
	total := 0
	for total < 6 {
		<-f.arrived
		f.gate <- struct{}{}
		got := sentFrames(t, <-f.tx)
		if len(got) > 2 {
			t.Fatalf("%d full frames in a page", len(got))
		}
		total += len(got)
	}
	waitFor(t, func() bool { return c.Stats().TxFrames == 12 })
}
