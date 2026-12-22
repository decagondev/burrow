package vfs

// bug0268_test.go - BUG-0268: describing /dev/fb0 opened it, and the last
// close of /dev/fb0 repaints the console, so any user's `ls -l /dev`, or a
// refused open (its path walk describes the name first), wiped the screen.
// Stat must not open a device. Cured by BUG-0263's change to Stat.

import (
	"testing"

	"burrow/kernel/fs/devfs"
)

type countedDevice struct{ opens int }

func (d *countedDevice) Open() (devfs.Device, error) { d.opens++; return d, nil }
func (d *countedDevice) Read([]byte) (int, error)    { return 0, nil }
func (d *countedDevice) Write(b []byte) (int, error) { return len(b), nil }

func TestBUG0268StatOpensNoDevice(t *testing.T) {
	dev, fb := devfs.New(), &countedDevice{}
	if err := dev.Register("fb0", fb, 0o660); err != nil {
		t.Fatal(err)
	}
	v := New()
	if err := v.Mount("dev", dev, "devfs"); err != nil {
		t.Fatal(err)
	}
	info, err := v.Stat("dev/fb0")
	if err != nil || info.Mode().Perm() != 0o660 {
		t.Fatalf("Stat = %v, %v", info, err)
	}
	if fb.opens != 0 {
		t.Errorf("Stat opened the device %d times", fb.opens)
	}
}
