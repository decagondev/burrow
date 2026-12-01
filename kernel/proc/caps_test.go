package proc_test

// caps_test.go - capget and capset (W31-S01): Linux's answer for root and
// for an ordinary user, the version handshake, and io_uring refused.

import (
	"syscall"
	"testing"
)

const (
	nrCapget, nrCapset = 125, 126
	nrIOUringSetup     = 425
	capV3              = 0x20080522
)

func TestCapget(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	hdr, data := uint64(scratch), uint64(scratch+16)
	put := func(version, pid uint32) {
		b := make([]byte, 8)
		le.PutUint32(b, version)
		le.PutUint32(b[4:], pid)
		if err := p.Mem().CopyOut(hdr, b); err != nil {
			t.Fatal(err)
		}
	}
	get := func() [6]uint32 {
		b := make([]byte, 24)
		p.Mem().CopyIn(data, b)
		var w [6]uint32
		for i := range w {
			w[i] = le.Uint32(b[4*i:])
		}
		return w
	}

	put(capV3, 0)
	if e := r.call(p, nrCapget, hdr, data); e != 0 {
		t.Fatalf("capget as root = %d", e)
	}
	// effective, permitted, inheritable; then the upper 32 capabilities
	if got, want := get(), [6]uint32{0xFFFFFFFF, 0xFFFFFFFF, 0, 0x1FF, 0x1FF, 0}; got != want {
		t.Errorf("root's capabilities = %#x, want %#x", got, want)
	}
	put(capV3, 0)
	if e := r.call(p, nrCapset, hdr, data); e != 0 {
		t.Errorf("capset of what root holds = %d", e)
	}

	put(0x1234, 0)
	if e := r.call(p, nrCapget, hdr, data); e != -int64(syscall.EINVAL) {
		t.Errorf("capget of an unknown version = %d, want EINVAL", e)
	}
	put(0x1234, 0) // W41-S01: with no data, Linux answers 0 (the version is written either way)
	if e := r.call(p, nrCapget, hdr, 0); e != 0 {
		t.Errorf("capget of an unknown version without data = %d, want 0", e)
	}
	b := make([]byte, 4)
	p.Mem().CopyIn(hdr, b)
	if v := le.Uint32(b); v != capV3 {
		t.Errorf("version written back = %#x, want %#x", v, capV3)
	}

	if e := r.call(p, nrSetresuid, 1000, 1000, 1000); e != 0 {
		t.Fatalf("setresuid = %d", e)
	}
	put(capV3, uint32(p.PID))
	if e := r.call(p, nrCapget, hdr, data); e != 0 {
		t.Fatalf("capget as a user = %d", e)
	}
	if got := get(); got != [6]uint32{} {
		t.Errorf("a user's capabilities = %#x, want none", got)
	}
	put(capV3, 0)
	p.Mem().CopyOut(data, []byte{1, 0, 0, 0})
	if e := r.call(p, nrCapset, hdr, data); e != -int64(syscall.EPERM) {
		t.Errorf("capset asking for a capability = %d, want EPERM", e)
	}
	put(capV3, 99999)
	if e := r.call(p, nrCapget, hdr, data); e != -int64(syscall.ESRCH) {
		t.Errorf("capget of no process = %d, want ESRCH", e)
	}
}

func TestIOUringRefused(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	if e := r.call(p, nrIOUringSetup, 8, scratch); e != -int64(syscall.ENOSYS) {
		t.Errorf("io_uring_setup = %d, want ENOSYS", e)
	}
}
