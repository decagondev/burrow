package proc_test

import (
	"testing"

	"burrow/kernel/proc"
)

// TestPin: pages lent to a device are the program's own, are there when it
// has let go of them, and go when both have.
func TestPin(t *testing.T) {
	m, nu := newMem(t)
	const va = 0x10000
	if err := m.Reserve(va, 3*proc.PageSize, proc.ProtWrite, false); err != nil {
		t.Fatal(err)
	}
	before := nu.FramesInUse()
	frames, release, err := m.Pin(va, 2*proc.PageSize, true)
	if err != nil || len(frames) != 2 {
		t.Fatalf("%v, %v", frames, err)
	}
	if err := m.CopyOut(va+proc.PageSize, []byte("seen")); err != nil {
		t.Fatal(err)
	}
	if got := string(nu.Frame(frames[1])[:4]); got != "seen" {
		t.Errorf("the device sees %q", got)
	}
	if err := m.Unmap(va, 3*proc.PageSize); err != nil {
		t.Fatal(err)
	}
	if n := nu.FramesInUse() - before; n != 2 {
		t.Errorf("%d frames while the device has two", n)
	}
	release()
	if n := nu.FramesInUse() - before; n != 0 {
		t.Errorf("%d frames left", n)
	}
	for _, r := range [][2]uint64{{va, proc.PageSize}, {va + 1, proc.PageSize}, {va, 0}, {proc.UserTop, proc.PageSize}} {
		if _, _, err := m.Pin(r[0], r[1], true); err == nil {
			t.Errorf("pinned %#x, %d", r[0], r[1])
		}
	}
}
