//go:build burrow

package main

// sysblock.go - the disks as Linux shows them (W42-S06): /sys/block and its
// links (kernel/sysblock), a block node in /dev for every disk and
// partition with Linux's numbers (devfs's RegisterBlock, block.Number),
// and /proc/partitions, all from one snapshot of block's registry rebuilt
// when a disk comes or goes (a stick plugged in or pulled out); a mount's
// source and number name its disk (mountSource). Never writes a disk: it
// reads partition tables only.
// Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md (S06).

import (
	"sort"
	"sync"

	"burrow/kernel/block"
	"burrow/kernel/block/part"
	"burrow/kernel/fs/devfs"
	"burrow/kernel/fsattr"
	"burrow/kernel/klog"
	"burrow/kernel/sysblock"
)

// blockTree is /sys's block part and /proc/partitions' text.
var blockTree = sysblock.New()

// diskNodes keeps /dev's block nodes in step with the snapshot.
type diskNodes struct {
	mu    sync.Mutex
	dev   *devfs.FS
	nodes map[string]bool
	log   *klog.Logger
}

// watchDisks builds the snapshot now and again after every change.
func watchDisks(dev *devfs.FS, log *klog.Logger) {
	n := &diskNodes{dev: dev, nodes: map[string]bool{}, log: log}
	n.rebuild()
	kick := make(chan struct{}, 1)
	block.Watch(func() {
		select {
		case kick <- struct{}{}:
		default: // one rebuild already waits: it sees this change too
		}
	})
	go func() {
		for range kick {
			n.rebuild()
		}
	}()
}

// rebuild reads every disk's partition table and replaces the snapshot and the nodes.
func (n *diskNodes) rebuild() {
	n.mu.Lock()
	defer n.mu.Unlock()
	var disks []sysblock.Disk
	devs := map[string]block.Device{}
	nums := map[string]uint64{}
	for _, name := range block.Names() {
		d, ok := block.Get(name)
		if !ok {
			continue
		}
		disk, parts, ok := describeDisk(name, d)
		if !ok {
			continue
		}
		disks = append(disks, disk)
		devs[name], nums[name] = d, fsattr.Mkdev(disk.Major, disk.Minor)
		for _, p := range disk.Parts {
			devs[p.Name], nums[p.Name] = parts[p.Name], fsattr.Mkdev(p.Major, p.Minor)
		}
	}
	blockTree.Set(disks)
	for name := range n.nodes {
		if _, still := devs[name]; !still {
			n.dev.Unregister(name)
			delete(n.nodes, name)
		}
	}
	for name, d := range devs {
		if !n.nodes[name] {
			if err := n.dev.RegisterBlock(name, d, nums[name]); err != nil {
				n.log.Warnf("/dev/%s: %v", name, err)
				continue
			}
			n.nodes[name] = true
		}
	}
}

// describeDisk is one disk's entry and its partitions' devices.
func describeDisk(name string, d block.Device) (sysblock.Disk, map[string]block.Device, bool) {
	major, minor, per, ok := block.Number(name)
	if !ok {
		return sysblock.Disk{}, nil, false
	}
	ss := uint64(d.SectorSize())
	disk := sysblock.Disk{Name: name, Major: major, Minor: minor, Minors: per,
		Sectors: d.Sectors() * ss / 512, SectorBytes: d.SectorSize()}
	_, w := d.(block.Writer)
	disk.ReadOnly = !w
	if r, ok := d.(block.Removable); ok {
		disk.Removable = r.Removable()
	}
	if m, ok := d.(block.Modeled); ok {
		disk.Model = m.ModelName()
	}
	disk.Stats = func() []uint64 { // W47-S01: block's counters, read at open
		s, _ := block.StatsOf(d)
		return s.Fields()
	}
	parts := map[string]block.Device{}
	l, err := part.Find(name, d, hasFileSystem)
	if err != nil {
		return disk, parts, true
	}
	add := func(num int, start uint64, pd block.Device) {
		if num <= 0 || uint32(num) >= per {
			return
		}
		pn := part.Name(name, num)
		disk.Parts = append(disk.Parts, sysblock.Part{Name: pn, Number: num, Start: start * ss / 512,
			Sectors: pd.Sectors() * ss / 512, Major: major, Minor: minor + uint32(num)})
		parts[pn] = pd
	}
	if l.ESP != nil { // shown as Linux shows it, though never mounted (PIT-99)
		add(l.ESP.Number, l.ESP.First, l.ESP.Device(d))
	}
	for _, v := range l.Volumes {
		add(v.Number, v.Start, v.Dev)
	}
	sort.Slice(disk.Parts, func(i, j int) bool { return disk.Parts[i].Number < disk.Parts[j].Number })
	return disk, parts, true
}

// mountSource names the disk or partition called volume as a mount's
// source ("/dev/sda1") and its number; 0 when no rule numbers it.
func mountSource(volume string) (string, uint64) {
	for _, disk := range block.Names() {
		major, minor, per, ok := block.Number(disk)
		if !ok {
			continue
		}
		if volume == disk {
			return "/dev/" + volume, fsattr.Mkdev(major, minor)
		}
		for i := uint32(1); i < per; i++ {
			if part.Name(disk, int(i)) == volume {
				return "/dev/" + volume, fsattr.Mkdev(major, minor+i)
			}
		}
	}
	return "/dev/" + volume, 0
}

// nameSource makes the mount at point name the disk or partition called
// volume and carry its number.
func (k *kernel) nameSource(point, volume string) {
	src, dev := mountSource(volume)
	k.fs.SetSource(point, src, dev)
}
