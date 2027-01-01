package devfs

// numbers_test.go - W41-S05: devices stat with Linux's numbers.

import (
	"testing"

	"burrow/kernel/fsattr"
)

func TestDevicesHaveLinuxNumbers(t *testing.T) {
	f := New()
	f.Group("fb0", 44)
	for _, n := range []string{"null", "full", "urandom", "fb0", "input/event2", "input/js0", "lattrace", "dri/card0", "dri/renderD128"} {
		f.Register(n, Null{}, 0o666)
	}
	for name, want := range map[string][2]uint32{"null": {1, 3}, "full": {1, 7}, "urandom": {1, 9},
		"fb0": {29, 0}, "input/event2": {13, 66}, "input/js0": {13, 0}, "lattrace": {0, 0}, "dri/card0": {226, 0}, "dri/renderD128": {226, 128}} {
		file, err := f.Open(name)
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		info, _ := file.Stat()
		a, _ := fsattr.Of(info)
		if a.Rdev != fsattr.Mkdev(want[0], want[1]) {
			t.Errorf("%s: rdev %#x, want %d:%d", name, a.Rdev, want[0], want[1])
		}
	}
	if fsattr.Mkdev(136, 300) != 0x10882c {
		t.Errorf("Mkdev(136, 300) = %#x", fsattr.Mkdev(136, 300))
	}
}
