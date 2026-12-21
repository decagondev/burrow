package proc_test

// bug0249_test.go - BUG-0249: recvmmsg (299) was unimplemented, and pasta,
// which relays a rootless container's UDP, crashed on the ENOSYS: Firefox
// in the Alpine container lost its network (W52-S06). sendmmsg (307) with it.

import (
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

const (
	mmsgBytes       = 64 // struct mmsghdr: a msghdr, then msg_len
	msgWaitforoneT  = 0x10000
	mmsgEntries     = scratch + 4000
	mmsgIovecs      = scratch + 4400
	mmsgBuffers     = scratch + 4600
	mmsgBufferBytes = 100
)

// mmsg writes n mmsghdrs at mmsgEntries, each with one iovec of bufLen bytes
// at its own buffer, no name and no control.
func (r *rig) mmsg(p *proc.Process, n int, bufLen uint64) {
	for i := uint64(0); i < uint64(n); i++ {
		var h []byte
		for _, w := range []uint64{0, 0, mmsgIovecs + 16*i, 1, 0, 0, 0, 0} {
			h = append(h, le64(w)...)
		}
		r.put(p, mmsgEntries+mmsgBytes*i, h)
		r.put(p, mmsgIovecs+16*i, append(le64(mmsgBuffers+mmsgBufferBytes*i), le64(bufLen)...))
	}
}

func msgLen(p *proc.Process, i uint64) uint32 {
	return le.Uint32(read(p, mmsgEntries+mmsgBytes*i+56, 4))
}

func TestBUG0249Mmsg(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	a, b := r.pair(p, sockDgram)
	r.mmsg(p, 3, 5)
	for i, s := range []string{"one", "two", "three"} {
		r.str(p, mmsgBuffers+mmsgBufferBytes*uint64(i), s)
		r.put(p, mmsgIovecs+16*uint64(i)+8, le64(uint64(len(s))))
	}
	if n := r.call(p, 307, a, mmsgEntries, 3, 0); n != 3 {
		t.Fatalf("sendmmsg = %d, want 3", n)
	}
	if l := msgLen(p, 2); l != 5 {
		t.Errorf("sendmmsg's msg_len[2] = %d, want 5", l)
	}
	r.mmsg(p, 3, mmsgBufferBytes)
	// MSG_WAITFORONE: after the first, as MSG_DONTWAIT
	if n := r.call(p, 299, b, mmsgEntries, 3, msgWaitforoneT, 0); n != 3 {
		t.Fatalf("recvmmsg = %d, want 3", n)
	}
	for i, s := range []string{"one", "two", "three"} {
		got := string(read(p, mmsgBuffers+mmsgBufferBytes*uint64(i), len(s)))
		if l := msgLen(p, uint64(i)); got != s || l != uint32(len(s)) {
			t.Errorf("message %d = %q (msg_len %d), want %q", i, got, l, s)
		}
	}
	r.call(p, 44, a, mmsgBuffers, 3, 0, 0, 0)
	if n := r.call(p, 299, b, mmsgEntries, 3, msgWaitforoneT, 0); n != 1 {
		t.Errorf("recvmmsg of one waiting = %d, want 1", n)
	}
	if e := r.call(p, 299, b, mmsgEntries, 3, msgDontwait, 0); e != -int64(syscall.EAGAIN) {
		t.Errorf("recvmmsg of none, MSG_DONTWAIT = %d, want EAGAIN", e)
	}
	if n := r.call(p, 299, b, mmsgEntries, 0, 0, 0); n != 0 {
		t.Errorf("recvmmsg of vlen 0 = %d", n)
	}
}

func TestBUG0249MmsgUDP(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	lo := [4]byte{127, 0, 0, 1}
	u := uint64(r.call(p, 41, afInet, sockDgram, 0))
	if e := r.call(p, 49, u, scratch+3100, r.in4(p, scratch+3100, lo, 7400)); e != 0 {
		t.Fatalf("bind = %d", e)
	}
	if e := r.call(p, 42, u, scratch+3100, 16); e != 0 { // connect to itself
		t.Fatalf("connect = %d", e)
	}
	r.mmsg(p, 2, 2)
	r.str(p, mmsgBuffers, "ab")
	r.str(p, mmsgBuffers+mmsgBufferBytes, "cd")
	if n := r.call(p, 307, u, mmsgEntries, 2, 0); n != 2 {
		t.Fatalf("sendmmsg = %d, want 2", n)
	}
	r.mmsg(p, 4, mmsgBufferBytes)
	if n := r.call(p, 299, u, mmsgEntries, 4, msgWaitforoneT, 0); n != 2 {
		t.Fatalf("recvmmsg = %d, want 2", n)
	}
	if got := string(read(p, mmsgBuffers+mmsgBufferBytes, 2)); got != "cd" || msgLen(p, 1) != 2 {
		t.Errorf("second datagram = %q (msg_len %d)", got, msgLen(p, 1))
	}
}
