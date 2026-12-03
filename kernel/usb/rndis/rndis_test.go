package rndis

// rndis_test.go: the messages' layouts, lengths a device gets wrong
// refused, frames wrapped and several unwrapped from one transfer, and
// the control channel against a scripted transport (a completion found
// by polling, an indication and a keepalive met on the way, a failure
// status, silence).

import (
	"bytes"
	"encoding/binary"
	"errors"
	"sync"
	"testing"
)

func TestRequestLayouts(t *testing.T) {
	b := Init(7, 16384)
	if len(b) != 24 || le(b, 0) != MsgInit || le(b, 4) != 24 || le(b, 8) != 7 || le(b, 12) != 1 || le(b, 20) != 16384 {
		t.Fatalf("init % x", b)
	}
	b = Set(9, OIDPacketFilter, []byte{0x0D, 0, 0, 0})
	if len(b) != 32 || le(b, 4) != 32 || le(b, 12) != OIDPacketFilter || le(b, 16) != 4 || le(b, 20) != 20 || b[28] != 0x0D {
		t.Fatalf("set % x", b)
	}
	if b = KeepaliveDone(3); le(b, 0) != MsgKeepDone || le(b, 8) != 3 || le(b, 12) != 0 {
		t.Fatalf("keepalive % x", b)
	}
}

// queryDone is a QUERY_CMPLT with v at offset off (from byte 8).
func queryDone(id, status uint32, v []byte, off uint32) []byte {
	b := header(MsgQueryDone, 24, id)
	put(b, 12, status)
	put(b, 16, uint32(len(v)))
	put(b, 20, off)
	b = append(b, v...)
	put(b, 4, uint32(len(b)))
	return b
}

func TestParseRefusesBadLengths(t *testing.T) {
	if _, err := Parse([]byte{1, 2, 3}); !errors.Is(err, ErrShort) {
		t.Errorf("3 bytes: %v", err)
	}
	b := queryDone(1, 0, []byte{1, 2, 3, 4, 5, 6}, 16)
	long := append([]byte(nil), b...)
	put(long, 4, 1000)
	if _, err := Parse(long); !errors.Is(err, ErrLength) {
		t.Errorf("a length past the end: %v", err)
	}
	m, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := m.buffer(16); err != nil || !bytes.Equal(v, []byte{1, 2, 3, 4, 5, 6}) {
		t.Fatalf("buffer % x %v", v, err)
	}
	for _, off := range []uint32{0, 4, 100, 0xFFFFFFF0} {
		m, _ := Parse(queryDone(1, 0, []byte{1, 2, 3, 4, 5, 6}, off))
		if _, err := m.buffer(16); err == nil {
			t.Errorf("offset %d accepted", off)
		}
	}
}

func TestFramesWrappedAndUnwrapped(t *testing.T) {
	var transfer []byte
	sizes := []int{60, 1514, 342}
	for _, n := range sizes {
		f := bytes.Repeat([]byte{byte(n)}, n)
		w := Wrap(f)
		if len(w) != PacketHeaderBytes+n || le(w, 8) != 36 || le(w, 12) != uint32(n) {
			t.Fatalf("wrap of %d: % x", n, w[:16])
		}
		transfer = append(transfer, w...)
	}
	transfer = append(transfer, 0) // a byte of padding
	var got []int
	if err := Unwrap(transfer, func(f []byte) { got = append(got, len(f)) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0] != 60 || got[1] != 1514 || got[2] != 342 {
		t.Fatalf("frames %v", got)
	}
}

func TestUnwrapRefusesBadPackets(t *testing.T) {
	good := Wrap(make([]byte, 60))
	cases := map[string]func(b []byte){
		"cut short":      func(b []byte) { put(b, 4, uint32(len(b)+100)) },
		"zero length":    func(b []byte) { put(b, 4, 0) },
		"data past it":   func(b []byte) { put(b, 12, 1000) },
		"data in header": func(b []byte) { put(b, 8, 4) },
		"offset wraps":   func(b []byte) { put(b, 8, 0xFFFFFFF0) },
		"not a packet":   func(b []byte) { put(b, 0, MsgIndicate) },
	}
	for name, spoil := range cases {
		b := append(append([]byte(nil), good...), good...)
		spoil(b[len(good):])
		frames := 0
		if err := Unwrap(b, func([]byte) { frames++ }); err == nil || frames != 1 {
			t.Errorf("%s: %d frames, %v", name, frames, err)
		}
	}
}

// script is a device's control side: each command's answers are queued.
type script struct {
	mu     sync.Mutex
	queue  [][]byte
	sent   [][]byte
	answer func(cmd []byte) [][]byte
}

func (s *script) Command(msg []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, append([]byte(nil), msg...))
	if s.answer != nil {
		s.queue = append(s.queue, s.answer(msg)...)
	}
	return nil
}

func (s *script) Response(buf []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		buf[0] = 0
		return 1, nil // QEMU's "nothing waiting"
	}
	b := s.queue[0]
	s.queue = s.queue[1:]
	return copy(buf, b), nil
}

func indication(status uint32) []byte {
	b := make([]byte, 20)
	put(b, 0, MsgIndicate)
	put(b, 4, 20)
	put(b, 8, status)
	return b
}

func TestConnFindsAnswersAmongIndications(t *testing.T) {
	keep := header(MsgKeepalive, 12, 55)
	s := &script{answer: func(cmd []byte) [][]byte {
		id := le(cmd, 8)
		switch le(cmd, 0) {
		case MsgInit:
			d := header(MsgInitDone, 52, id)
			put(d, 36, 9000)
			return [][]byte{indication(StatusMediaDisconn), keep, d}
		case MsgQuery:
			return [][]byte{queryDone(id, 0, []byte{2, 0, 0, 0, 0, 1}, 16)}
		}
		return nil
	}}
	c := New(s)
	links := make(chan bool, 4)
	c.OnLink(func(up bool) { links <- up })
	d, err := c.Init(16384)
	if err != nil || d.MaxTransfer != 9000 {
		t.Fatalf("init %+v %v", d, err)
	}
	if c.LinkUp() || <-links {
		t.Fatal("a disconnect indication left the link up")
	}
	if last := s.sent[len(s.sent)-1]; le(last, 0) != MsgKeepDone || le(last, 8) != 55 {
		t.Fatalf("the keepalive was not answered: % x", last)
	}
	if v, err := c.Query(OIDPermanentAddr); err != nil || len(v) != 6 || v[0] != 2 {
		t.Fatalf("query % x %v", v, err)
	}
	s.queue = append(s.queue, indication(StatusMediaConnect))
	if err := c.Notified(); err != nil || !c.LinkUp() {
		t.Fatalf("connect: %v, link %v", err, c.LinkUp())
	}
}

func TestConnStatusAndSilence(t *testing.T) {
	s := &script{answer: func(cmd []byte) [][]byte {
		if le(cmd, 0) != MsgSet {
			return nil
		}
		d := header(MsgSetDone, 16, le(cmd, 8))
		put(d, 12, 0xC00000BB) // not supported
		return [][]byte{d}
	}}
	c := New(s)
	if err := c.SetOID(OIDPacketFilter, binary.LittleEndian.AppendUint32(nil, 1)); err == nil {
		t.Error("a failed SET passed")
	}
	if testing.Short() {
		return
	}
	if _, err := c.Query(OIDMaxFrameSize); !errors.Is(err, ErrTimeout) {
		t.Errorf("silence: %v", err)
	}
}
