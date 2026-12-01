//go:build burrow

package main

// sysfs.go - the little of /sys that programs read (W32-S01): a read-only
// tree at /sys whose one fact so far is the framebuffer's bus. Xorg's
// fbdevhw opens /dev/fb0 only when /sys/class/graphics/fb0/device/
// subsystem is a link that does not name PCI; on Linux a firmware
// framebuffer's names the platform bus, and so does Burrow's. Never a
// sysfs: no attributes, no uevents, nothing written after boot.
// Docs: docs/04-plan/waves/WAVE-32-gtk.md.

import (
	"io/fs"
	"time"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/fsattr"
	"burrow/kernel/klog"
)

// mountSys mounts /sys; withFB adds fb0 on the platform bus.
func (k *kernel) mountSys(withFB bool, log *klog.Logger) {
	m := memfs.New()
	now := time.Now()
	root := fsattr.New{Mode: 0o755, Mtime: now}
	for _, dir := range []string{"bus/platform/devices", "class/graphics", "devices/platform", "fs/cgroup"} { // fs/cgroup: a container mounts cgroup2 on it (W41-S05)
		if err := m.MkdirAll(dir, 0o755, now); err != nil {
			log.Errorf("/sys/%s: %v", dir, err)
			return
		}
	}
	if withFB {
		if err := m.MkdirAll("class/graphics/fb0/device", 0o755, now); err == nil {
			err = m.Symlink("../../../../bus/platform", "class/graphics/fb0/device/subsystem", root)
			if err != nil {
				log.Errorf("/sys fb0: %v", err)
			}
		}
	}
	if err := k.fs.Mount("sys", sysTree{m}, "sysfs"); err != nil {
		log.Errorf("/sys: %v", err)
		return
	}
	sysFS = sysTree{m} // mount(2)'s sysfs (W39-S01, mounttypes.go)
}

// sysFS is /sys's tree once mounted.
var sysFS fs.FS

// sysTree passes on reading and links only: /sys is read-only.
type sysTree struct{ m *memfs.FS }

func (s sysTree) Open(name string) (fs.File, error)      { return s.m.Open(name) }
func (s sysTree) ReadLink(name string) (string, error)   { return s.m.ReadLink(name) }
func (s sysTree) Lstat(name string) (fs.FileInfo, error) { return s.m.Lstat(name) }
