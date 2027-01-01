//go:build burrow

package main

// sysfs.go - the little of /sys that programs read (W32-S01): a read-only
// tree at /sys whose one fact so far is the framebuffer's bus. Xorg's
// fbdevhw opens /dev/fb0 only when /sys/class/graphics/fb0/device/
// subsystem is a link that does not name PCI; on Linux a firmware
// framebuffer's names the platform bus, and so does Burrow's. Since W42-S06
// the disks too: block, class/block, dev/block and devices/virtual/block
// are kernel/sysblock's tree (sysblock.go), and since W44-S03 kernel/mm's
// page-size files (sysmm.go), since W44-S04 devices/system/cpu and node
// (syscpu.go), since W48-S05 class/net (sysnet.go), since W51-S05 fb0's
// virtual_size and bits_per_pixel, since W60-S07 the cameras. Never a sysfs: no uevents,
// nothing written. Docs: docs/04-plan/waves/WAVE-32-gtk.md, WAVE-42-usb-tethering.md.

import (
	"fmt"
	"io/fs"
	"time"

	"burrow/kernel/drivers/bga"
	"burrow/kernel/fs/memfs"
	"burrow/kernel/fsattr"
	"burrow/kernel/klog"
	"burrow/kernel/sysblock"
	"burrow/kernel/v4l2"
)

// mountSys mounts /sys; withFB adds fb0 on the platform bus.
func (k *kernel) mountSys(withFB bool, log *klog.Logger) {
	m := memfs.New()
	now := time.Now()
	root := fsattr.New{Mode: 0o755, Mtime: now}
	dirs := append([]string{"bus/platform/devices", "class/graphics", "devices/platform", "fs/cgroup"}, sysblock.Prefixes...)
	for _, dir := range dirs { // fs/cgroup: a container mounts cgroup2 on it (W41-S05)
		if err := m.MkdirAll(dir, 0o755, now); err != nil {
			log.Errorf("/sys/%s: %v", dir, err)
			return
		}
	}
	if err := addSysMM(m, now); err != nil { // W44-S03: THP and huge page sizes (sysmm.go)
		log.Errorf("/sys/kernel/mm: %v", err)
	}
	if err := addSysCPU(m, now); err != nil { // W44-S04: the CPUs, their caches, one node (syscpu.go)
		log.Errorf("/sys/devices/system: %v", err)
	}
	if err := addSysNet(m, now); err != nil { // W48-S05: class/net (sysnet.go)
		log.Errorf("/sys/class/net: %v", err)
	}
	if err := v4l2.ShowIn(m); err != nil { // W60-S07: cameras, in class/video4linux
		log.Errorf("/sys/class/video4linux: %v", err)
	}
	for _, d := range cards { // W61-S03: graphics cards, in class/drm
		if err := d.ShowIn(m); err != nil {
			log.Errorf("/sys/class/drm: %v", err)
		}
	}
	if withFB {
		if err := m.MkdirAll("class/graphics/fb0/device", 0o755, now); err == nil {
			err = m.Symlink("../../../../bus/platform", "class/graphics/fb0/device/subsystem", root)
			if err == nil { // W51-S05: the mode, as Linux's fbdev shows it (burrowfetch, for any user)
				err = addFBMode(m, now)
			}
			if err != nil {
				log.Errorf("/sys fb0: %v", err)
			}
		}
	}
	if err := k.fs.Mount("sys", sysTree{m, blockTree}, "sysfs"); err != nil {
		log.Errorf("/sys: %v", err)
		return
	}
	sysFS = sysTree{m, blockTree} // mount(2)'s sysfs (W39-S01, mounttypes.go)
}

// addFBMode writes fb0's virtual_size and bits_per_pixel as Linux does,
// readable by anyone (/dev/fb0 is the video group's).
func addFBMode(m *memfs.FS, now time.Time) error {
	mode := bga.Current()
	files := map[string]string{
		"virtual_size":   fmt.Sprintf("%d,%d\n", mode.Width, mode.Height),
		"bits_per_pixel": fmt.Sprintf("%d\n", mode.BPP),
	}
	for name, text := range files {
		if err := m.WriteFile("class/graphics/fb0/"+name, []byte(text), 0o444, now); err != nil {
			return err
		}
	}
	return nil
}

// sysFS is /sys's tree once mounted.
var sysFS fs.FS

// sysTree passes on reading and links only: /sys is read-only. The disks'
// directories are blocks' (W42-S06).
type sysTree struct {
	m      *memfs.FS
	blocks *sysblock.FS
}

func (s sysTree) Open(name string) (fs.File, error) {
	if sysblock.Owns(name) {
		return s.blocks.Open(name)
	}
	return s.m.Open(name)
}

func (s sysTree) ReadLink(name string) (string, error) {
	if sysblock.Owns(name) {
		return s.blocks.ReadLink(name)
	}
	return s.m.ReadLink(name)
}

func (s sysTree) Lstat(name string) (fs.FileInfo, error) {
	if sysblock.Owns(name) {
		return s.blocks.Lstat(name)
	}
	return s.m.Lstat(name)
}
