package v4l2

import (
	"io/fs"
	"testing"

	"burrow/kernel/fs/devfs"
	"burrow/kernel/fs/memfs"
)

// A camera that was there before /sys, and one plugged in after.
func TestCamerasInSys(t *testing.T) {
	dev, m := devfs.New(), memfs.New()
	_, first, err := Add(dev, &fakeCamera{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ShowIn(m); err != nil {
		t.Fatal(err)
	}
	defer func() { sys = nil }()
	_, second, err := Add(dev, &fakeCamera{})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"dev/char/81:0/uevent":          "MAJOR=81\nMINOR=0\nDEVNAME=video0\n",
		"dev/char/81:1/uevent":          "MAJOR=81\nMINOR=1\nDEVNAME=video1\n",
		"class/video4linux/video1/name": (&fakeCamera{}).Name() + "\n",
	} {
		if b, err := fs.ReadFile(m, name); err != nil || string(b) != want {
			t.Errorf("%s = %q, %v", name, b, err)
		}
	}
	first()
	second()
	for _, dir := range []string{"dev/char", "class/video4linux"} {
		if left, _ := fs.ReadDir(m, dir); len(left) != 0 {
			t.Errorf("%s still has %v", dir, left)
		}
	}
}
