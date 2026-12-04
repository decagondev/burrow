package usb

// cdcecm_test.go: CDC-ECM against a fake device (W42-S01): the
// descriptors parsed with their alternate settings and functional
// descriptors, the setting and filter requests, frames both ways with the
// padding byte, a full queue, the link from notifications, a stall
// cleared, and a device that goes away.

import (
	"errors"
	"sync"
	"testing"
	"time"

	"burrow/kernel/netdev"
)

// ecmConfig is an ECM function as the spec's example lays it out: a
// communications interface with header, union and Ethernet descriptors
// and an interrupt endpoint; a data interface whose setting 1 has the
// bulk endpoints (512-byte packets).
var ecmConfig = []byte{
	0x09, 0x02, 0x50, 0x00, 0x02, 0x01, 0x00, 0x80, 0x32,
	0x09, 0x04, 0x00, 0x00, 0x01, 0x02, 0x06, 0x00, 0x00,
	0x05, 0x24, 0x00, 0x10, 0x01,
	0x05, 0x24, 0x06, 0x00, 0x01,
	0x0D, 0x24, 0x0F, 0x03, 0x00, 0x00, 0x00, 0x00, 0xEA, 0x05, 0x00, 0x00, 0x00,
	0x07, 0x05, 0x81, 0x03, 0x10, 0x00, 0x08,
	0x09, 0x04, 0x01, 0x00, 0x00, 0x0A, 0x00, 0x00, 0x00,
	0x09, 0x04, 0x01, 0x01, 0x02, 0x0A, 0x00, 0x00, 0x00,
	0x07, 0x05, 0x82, 0x02, 0x00, 0x02, 0x00,
	0x07, 0x05, 0x02, 0x02, 0x00, 0x02, 0x00,
}

type transfer struct {
	b   []byte
	err error
}

// fakeECM answers control requests and serves its three pipes from
// channels: rx is what bulk IN returns, tx gets what bulk OUT sends.
type fakeECM struct {
	mu       sync.Mutex
	requests []Setup
	rx       chan transfer
	tx       chan []byte
	notes    chan []byte
}

func newFakeECM() *fakeECM {
	return &fakeECM{rx: make(chan transfer, 8), tx: make(chan []byte, 256), notes: make(chan []byte, 4)}
}

func (f *fakeECM) Control(s Setup, data []byte) (int, error) {
	f.mu.Lock()
	f.requests = append(f.requests, s)
	f.mu.Unlock()
	switch {
	case s.Request == ReqGetDescriptor && s.Value == DescString<<8|3:
		b := []byte{26, DescString}
		for _, ch := range "525400123456" {
			b = append(b, byte(ch), 0)
		}
		return copy(data, b), nil
	case s.Request == reqSetPacketFilter:
		return 0, ErrStall // optional
	}
	return 0, nil
}

func (f *fakeECM) Open(ep Endpoint) (Pipe, error) {
	switch {
	case ep.Type() == XferInterrupt:
		return pipeFunc(func(b []byte) (int, error) {
			n, ok := <-f.notes
			if !ok {
				return 0, errors.New("gone")
			}
			return copy(b, n), nil
		}), nil
	case ep.In():
		return pipeFunc(func(b []byte) (int, error) {
			t := <-f.rx
			return copy(b, t.b), t.err
		}), nil
	}
	return pipeFunc(func(b []byte) (int, error) {
		f.tx <- append([]byte(nil), b...)
		return len(b), nil
	}), nil
}

func (f *fakeECM) sawRequest(req uint8, value uint16) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.requests {
		if s.Request == req && s.Value == value {
			return true
		}
	}
	return false
}

func openFake(t *testing.T) (*fakeECM, *Card) {
	t.Helper()
	cfg, err := ParseConfig(ecmConfig)
	if err != nil {
		t.Fatal(err)
	}
	f := newFakeECM()
	c, err := openECM(f, cfg, cfg.Interfaces[0], t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	return f, c
}

func TestParseConfigKeepsSettingsAndFunctionals(t *testing.T) {
	cfg, err := ParseConfig(ecmConfig)
	if err != nil || len(cfg.Interfaces) != 2 {
		t.Fatalf("%+v %v", cfg, err)
	}
	ctl, data := cfg.Interfaces[0], cfg.Interfaces[1]
	if len(ctl.Extra) != 3 || ctl.Extra[2][1] != cdcEthernet || len(ctl.Endpoints) != 1 {
		t.Fatalf("control %+v", ctl)
	}
	if len(data.Endpoints) != 0 || len(data.Alts) != 1 || data.Alts[0].AltSetting != 1 || len(data.Alts[0].Endpoints) != 2 {
		t.Fatalf("data %+v", data)
	}
}

func TestECMOpens(t *testing.T) {
	f, c := openFake(t)
	if c.MAC() != (netdev.MAC{0x52, 0x54, 0, 0x12, 0x34, 0x56}) || c.MTU() != 1500 || !c.LinkUp() {
		t.Fatalf("MAC %v MTU %d link %v", c.MAC(), c.MTU(), c.LinkUp())
	}
	if !f.sawRequest(ReqSetInterface, 0) || !f.sawRequest(ReqSetInterface, 1) {
		t.Fatalf("requests %+v", f.requests)
	}
}

func TestECMFramesBothWays(t *testing.T) {
	f, c := openFake(t)
	got := make(chan []byte, 1)
	c.SetReceiver(func(b []byte) { got <- b })
	frame := make([]byte, 60)
	frame[0] = 0xFF
	f.rx <- transfer{b: frame}
	select {
	case b := <-got:
		if len(b) != 60 || b[0] != 0xFF {
			t.Fatalf("received % x", b[:8])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no frame received")
	}
	for _, n := range []int{100, 512, 1024} {
		if err := c.Send(make([]byte, n)); err != nil {
			t.Fatal(err)
		}
		want := n
		if n%512 == 0 {
			want++ // the padding byte: no zero-length packet needed
		}
		if b := <-f.tx; len(b) != want {
			t.Fatalf("sent %d bytes for %d", len(b), n)
		}
	}
	if s := c.Stats(); s.RxFrames != 1 || s.TxFrames != 3 || s.TxBytes != 1636 {
		t.Fatalf("stats %+v", s)
	}
}

func TestECMFullQueueIsBusy(t *testing.T) {
	cfg, _ := ParseConfig(ecmConfig)
	f := newFakeECM()
	f.tx = make(chan []byte) // nobody reads: the first send blocks the card
	c, err := openECM(f, cfg, cfg.Interfaces[0], t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	busy := false
	for i := 0; i < txQueueFrames+8 && !busy; i++ {
		busy = errors.Is(c.Send(make([]byte, 64)), netdev.ErrBusy)
	}
	if !busy || c.Stats().TxBusy == 0 {
		t.Fatal("a full queue never said busy")
	}
}

func TestECMLinkFollowsNotifications(t *testing.T) {
	f, c := openFake(t)
	f.notes <- []byte{0xA1, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	waitFor(t, func() bool { return !c.LinkUp() })
	f.notes <- []byte{0xA1, 0x2A, 0, 0, 0, 0, 8, 0, 0, 0, 0, 0, 0, 0, 0, 0} // a speed change, passed over
	f.notes <- []byte{0xA1, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00}
	waitFor(t, c.LinkUp)
}

func TestECMStallClearedThenGone(t *testing.T) {
	f, c := openFake(t)
	got := make(chan []byte, 1)
	c.SetReceiver(func(b []byte) { got <- b })
	f.rx <- transfer{err: ErrStall}
	f.rx <- transfer{b: make([]byte, 64)}
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("no frame after a stall")
	}
	if !f.sawRequest(reqClearFeat, featureHalt) {
		t.Fatal("the stall was not cleared")
	}
	f.rx <- transfer{err: errors.New("device gone")}
	select {
	case <-c.Gone():
	case <-time.After(5 * time.Second):
		t.Fatal("the card did not stop")
	}
	if c.LinkUp() || !errors.Is(c.Send(make([]byte, 64)), errCardGone) {
		t.Fatal("a gone card still up or sending")
	}
}

// TestECMNotificationsGoneEndsCard: the notification pipe failing (the
// device pulled, W42-S05) ends the card as the data pipes' would, once.
func TestECMNotificationsGoneEndsCard(t *testing.T) {
	f, c := openFake(t)
	close(f.notes)
	select {
	case <-c.Gone():
	case <-time.After(5 * time.Second):
		t.Fatal("the card did not stop")
	}
	if c.LinkUp() {
		t.Fatal("a gone card still up")
	}
	f.rx <- transfer{err: errors.New("device gone")} // the receiver's error after it: no second end
}

// aheadPipe is a bulk IN that can keep transfers queued (W42-S07).
type aheadPipe struct {
	Pipe
	n, size int
}

func (p *aheadPipe) ReadAhead(n, size int) error { p.n, p.size = n, size; return nil }

// behindPipe is a bulk OUT that can keep transfers in flight.
type behindPipe struct {
	Pipe
	n int
}

func (p *behindPipe) WriteBehind(n int) error { p.n = n; return nil }

// aheadECM is fakeECM whose bulk IN offers ReadAhead.
type aheadECM struct {
	*fakeECM
	in  *aheadPipe
	out *behindPipe
}

func (f *aheadECM) Open(ep Endpoint) (Pipe, error) {
	p, err := f.fakeECM.Open(ep)
	if err == nil && ep.In() && ep.Type() == XferBulk {
		f.in = &aheadPipe{Pipe: p}
		return f.in, nil
	}
	if err == nil && !ep.In() && ep.Type() == XferBulk {
		f.out = &behindPipe{Pipe: p}
		return f.out, nil
	}
	return p, err
}

func TestCardAsksReadAheadAndWriteBehind(t *testing.T) {
	cfg, _ := ParseConfig(ecmConfig)
	f := &aheadECM{fakeECM: newFakeECM()}
	c, err := openECM(f, cfg, cfg.Interfaces[0], t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	if f.in == nil || f.in.n != rxQueue || f.in.size != ecmRxBytes {
		t.Fatalf("read-ahead %+v", f.in)
	}
	if f.out == nil || f.out.n != txInFlight {
		t.Fatalf("write-behind %+v", f.out)
	}
	got := make(chan []byte, 1)
	c.SetReceiver(func(b []byte) { got <- b })
	f.rx <- transfer{b: make([]byte, 60)}
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("no frame through the read-ahead pipe")
	}
}
