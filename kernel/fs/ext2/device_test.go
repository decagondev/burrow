package ext2_test

// device_test.go - device nodes (W41-S03): an overlay's whiteout (a
// character device 0/0), small and large numbers kept as Linux keeps them
// (debugfs reads them back), Attr.Rdev after a remount, and removal, with
// e2fsck clean after each.

import (
	"io/fs"
	"strings"
	"testing"

	"burrow/kernel/fsattr"
)

func TestDeviceNodes(t *testing.T) {
	img := blank(t)
	e, done := mountRW(t, img)
	devs := map[string]uint64{
		"whiteout": 0,
		"null":     1<<8 | 3,                   // 1:3
		"sda1":     8<<8 | 1,                   // 8:1, a block device
		"big":      0x70 | 300<<8 | 0x1100<<12, // 300:4464, past the old encoding
	}
	for name, rdev := range devs {
		mode := fs.ModeDevice | fs.ModeCharDevice
		if name == "sda1" {
			mode = fs.ModeDevice
		}
		if err := e.MakeDeviceAs(name, fsattr.New{Mode: mode | 0o600}, rdev); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	done()
	fsck(t, img, "after making devices")
	dbg := tool(t, "debugfs")
	for name, want := range map[string]string{"null": "Device major/minor number: 01:03", "sda1": "Type: block special",
		"big": "Device major/minor number: 300:4464"} {
		if s := run(t, dbg, "-R", "stat /"+name, img); !strings.Contains(s, want) {
			t.Errorf("debugfs stat /%s lacks %q:\n%s", name, want, s)
		}
	}
	e, done = mountRW(t, img)
	for name, rdev := range devs {
		info, err := e.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		if a, _ := fsattr.Of(info); a.Rdev != rdev || info.Mode()&fs.ModeDevice == 0 {
			t.Errorf("%s: mode %v rdev %#x, want %#x", name, info.Mode(), a.Rdev, rdev)
		}
	}
	for name := range devs {
		if err := e.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	done()
	fsck(t, img, "after removing them")
}
