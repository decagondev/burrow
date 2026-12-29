package proc_test

// inetcmsg_test.go - W29-S04: IPv6's hop limit and traffic class as
// control messages (sendmsg gives them for one datagram, recvmsg reports
// them when asked, cut short as Linux's put_cmsg does), and TCP_QUICKACK.

import (
	"encoding/binary"
	"testing"

	"burrow/kernel/proc"
)

func le64(v uint64) []byte { return binary.LittleEndian.AppendUint64(nil, v) }

// cmsgInt is one control message holding an int, padded to 24 bytes.
func cmsgInt(level, typ uint32, v int32) []byte {
	b := le64(20)
	b = binary.LittleEndian.AppendUint32(b, level)
	b = binary.LittleEndian.AppendUint32(b, typ)
	b = binary.LittleEndian.AppendUint32(b, uint32(v))
	return append(b, 0, 0, 0, 0)
}

// msghdr at va: no name unless nameVA, one iovec at va+64, control at ctl.
func (r *rig) msghdr(p *proc.Process, va, nameVA, nameLen, buf, bufLen, ctl, ctlLen uint64) {
	var h []byte
	for _, w := range []uint64{nameVA, nameLen, va + 64, 1, ctl, ctlLen, 0} {
		h = append(h, le64(w)...)
	}
	r.put(p, va, h)
	r.put(p, va+64, append(le64(buf), le64(bufLen)...))
}

func TestInetIPv6ControlMessages(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	lo6 := [16]byte{15: 1}
	u := uint64(r.call(p, 41, afInet6, sockDgram, 0))
	if e := r.call(p, 49, u, scratch+3100, r.in6(p, scratch+3100, lo6, 7300)); e != 0 {
		t.Fatalf("bind = %d", e)
	}
	r.put(p, scratch+3000, []byte{1, 0, 0, 0})
	for _, opt := range []uint64{51, 66} { // IPV6_RECVHOPLIMIT, IPV6_RECVTCLASS
		if e := r.call(p, 54, u, 41, opt, scratch+3000, 4); e != 0 {
			t.Fatalf("setsockopt(IPPROTO_IPV6, %d) = %d", opt, e)
		}
	}
	v := uint64(r.call(p, 41, afInet6, sockDgram, 0))
	send := func(hop, class int32) {
		r.str(p, scratch, "hello")
		r.put(p, scratch+1000, append(cmsgInt(41, 67, class), cmsgInt(41, 52, hop)...))
		r.msghdr(p, scratch+800, scratch+3200, r.in6(p, scratch+3200, lo6, 7300), scratch, 5, scratch+1000, 48)
		if n := r.call(p, 46, v, scratch+800, 0); n != 5 {
			t.Fatalf("sendmsg = %d", n)
		}
	}
	recv := func(room uint64) (n int64, ctl []byte, flags uint32) {
		r.msghdr(p, scratch+1200, 0, 0, scratch+100, 64, scratch+1400, room)
		n = r.call(p, 47, u, scratch+1200, 0)
		got := binary.LittleEndian.Uint64(read(p, scratch+1240, 8))
		return n, read(p, scratch+1400, int(got)), binary.LittleEndian.Uint32(read(p, scratch+1248, 4))
	}
	send(7, 40)
	n, ctl, flags := recv(64)
	want := append(cmsgInt(41, 52, 7), cmsgInt(41, 67, 40)...)
	if n != 5 || string(ctl) != string(want) || flags != 0 {
		t.Errorf("recvmsg = %d, control % x, flags %#x; want 5, % x, 0", n, ctl, flags, want)
	}
	// room for the first message alone, unpadded: it is whole, the second is dropped
	send(9, 0)
	if n, ctl, flags = recv(20); n != 5 || string(ctl) != string(cmsgInt(41, 52, 9)[:20]) || flags != 0x8 {
		t.Errorf("recvmsg with 20 bytes = %d, % x, flags %#x; want the hop limit and MSG_CTRUNC", n, ctl, flags)
	}
	// room for part of the first: it is cut, its cmsg_len what fit
	send(9, 0)
	if n, ctl, flags = recv(18); n != 5 || len(ctl) != 18 || binary.LittleEndian.Uint64(ctl) != 18 || flags != 0x8 {
		t.Errorf("recvmsg with 18 bytes = %d, % x, flags %#x; want an 18-byte message and MSG_CTRUNC", n, ctl, flags)
	}
	r.put(p, scratch+1000, cmsgInt(41, 52, 256))
	r.msghdr(p, scratch+800, scratch+3200, r.in6(p, scratch+3200, lo6, 7300), scratch, 5, scratch+1000, 24)
	if e := r.call(p, 46, v, scratch+800, 0); e != -22 {
		t.Errorf("sendmsg with a hop limit of 256 = %d, want EINVAL", e)
	}
}

func TestInetQuickack(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	s := uint64(r.call(p, 41, afInet, sockStream, 0))
	r.put(p, scratch+3000, []byte{1, 0, 0, 0})
	if e := r.call(p, 54, s, 6, 12, scratch+3000, 4); e != 0 { // TCP_QUICKACK
		t.Fatalf("setsockopt(TCP_QUICKACK) = %d", e)
	}
	if v := r.intOpt(p, s, 6, 12); v != 1 {
		t.Errorf("TCP_QUICKACK = %d, want 1", v)
	}
}

// BUG-0287: RFC 2292's IPV6_HOPLIMIT, which busybox's ping sets, was
// refused, and its replies said ttl=-1.
func TestBUG0287OldHopLimitOption(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	lo6 := [16]byte{15: 1}
	u := uint64(r.call(p, 41, afInet6, sockDgram, 0))
	if e := r.call(p, 49, u, scratch+3100, r.in6(p, scratch+3100, lo6, 7301)); e != 0 {
		t.Fatalf("bind = %d", e)
	}
	r.put(p, scratch+3000, []byte{1, 0, 0, 0})
	want := cmsgInt(41, 8, 64)
	for _, opt := range []uint64{8, 51} { // IPV6_2292HOPLIMIT, then IPV6_RECVHOPLIMIT beside it
		if e := r.call(p, 54, u, 41, opt, scratch+3000, 4); e != 0 {
			t.Fatalf("setsockopt(IPPROTO_IPV6, %d) = %d", opt, e)
		}
		if opt == 51 {
			want = append(cmsgInt(41, 52, 64), want...)
		}
		r.str(p, scratch, "hello")
		if n := r.call(p, 44, u, scratch, 5, 0, scratch+3200, r.in6(p, scratch+3200, lo6, 7301)); n != 5 {
			t.Fatalf("sendto = %d", n)
		}
		r.msghdr(p, scratch+1200, 0, 0, scratch+100, 64, scratch+1400, 96)
		if n := r.call(p, 47, u, scratch+1200, 0); n != 5 {
			t.Fatalf("recvmsg = %d", n)
		}
		got := binary.LittleEndian.Uint64(read(p, scratch+1240, 8))
		if ctl := read(p, scratch+1400, int(got)); string(ctl) != string(want) {
			t.Errorf("after option %d: control % x, want % x", opt, ctl, want)
		}
	}
}
