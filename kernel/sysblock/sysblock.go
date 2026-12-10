// Package sysblock is the block part of /sys (W42-S06): what lsblk, blkid
// and udev-less programs read about disks, generated from a snapshot of
// them that the kernel replaces when a disk comes or goes. Paths are
// relative to /sys:
//
//	block/<disk>                         -> ../devices/virtual/block/<disk>
//	class/block/<disk or part>           -> ../../devices/virtual/block/<disk>[/<part>]
//	dev/block/<major>:<minor>            -> the same
//	devices/virtual/block/<disk>/        dev size ro removable range stat uevent
//	                                     holders/ slaves/ queue/ device/ <part>/
//	devices/virtual/block/<disk>/<part>/ dev size start partition ro uevent holders/
//
// Sizes count 512-byte sectors whatever the disk's own, as Linux's do.
// Read-only; never a sysfs: nothing is written, no uevents.
// Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md (S06).
package sysblock

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Part is one partition of a disk.
type Part struct {
	Name           string // "sda1"
	Number         int
	Start, Sectors uint64 // in 512-byte sectors
	Major, Minor   uint32
}

// Disk is one disk and its partitions.
type Disk struct {
	Name         string
	Major, Minor uint32
	Minors       uint32 // the minors it has (range)
	Sectors      uint64 // in 512-byte sectors
	SectorBytes  int    // its logical block size
	ReadOnly     bool
	Removable    bool
	Model        string          // device/model, when known
	Stats        func() []uint64 // W47-S01: the 17 numbers of stat; nil: zeros
	Parts        []Part
}

// FS is the tree; safe for concurrent use.
type FS struct {
	mu    sync.RWMutex
	disks []Disk
	when  time.Time
}

// New is an empty tree.
func New() *FS { return &FS{when: time.Now()} }

// Set replaces the disks (in any order; listed by name).
func (f *FS) Set(disks []Disk) {
	d := append([]Disk(nil), disks...)
	sort.Slice(d, func(i, j int) bool { return d[i].Name < d[j].Name })
	f.mu.Lock()
	f.disks, f.when = d, time.Now()
	f.mu.Unlock()
}

// Prefixes are the directories of /sys this tree answers for.
var Prefixes = []string{"block", "class/block", "dev/block", "devices/virtual/block"}

// Owns says whether name (relative to /sys) is in this tree.
func Owns(name string) bool {
	for _, p := range Prefixes {
		if name == p || strings.HasPrefix(name, p+"/") {
			return true
		}
	}
	return false
}

const devices = "devices/virtual/block"

// node is one name: a directory (list), a file (data) or a link (target).
type node struct {
	list   []string
	data   string
	target string
	isDir  bool
}

// lookup finds name in the snapshot.
func (f *FS) lookup(name string) (node, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	parts := strings.Split(name, "/")
	switch {
	case name == ".": // the directories above the tree, for a tree alone (tests); /sys has its own
		return dir([]string{"block", "class", "dev", "devices"}), true
	case name == "class" || name == "dev":
		return dir([]string{"block"}), true
	case name == "devices":
		return dir([]string{"virtual"}), true
	case name == "devices/virtual":
		return dir([]string{"block"}), true
	case name == "block":
		return dir(f.names(false)), true
	case name == "class/block":
		return dir(f.names(true)), true
	case name == "dev/block":
		var l []string
		f.each(func(d *Disk, p *Part) { l = append(l, numberOf(d, p)) })
		return dir(l), true
	case name == devices:
		return dir(f.names(false)), true
	case len(parts) == 2 && parts[0] == "block":
		if d := f.disk(parts[1]); d != nil {
			return link("../" + devices + "/" + d.Name), true
		}
	case len(parts) == 3 && parts[0] == "class":
		if d, p := f.find(parts[2]); d != nil {
			return link("../../" + devices + "/" + pathOf(d, p)), true
		}
	case len(parts) == 3 && parts[0] == "dev":
		var found string
		f.each(func(d *Disk, p *Part) {
			if numberOf(d, p) == parts[2] {
				found = pathOf(d, p)
			}
		})
		if found != "" {
			return link("../../" + devices + "/" + found), true
		}
	case strings.HasPrefix(name, devices+"/"):
		return f.inDevice(strings.Split(strings.TrimPrefix(name, devices+"/"), "/"))
	}
	return node{}, false
}

func dir(l []string) node      { return node{list: l, isDir: true} }
func file(s string) node       { return node{data: s} }
func link(t string) node       { return node{target: t} }
func lines(s ...string) string { return strings.Join(s, "\n") + "\n" }

// names lists the disks, and with parts their partitions too.
func (f *FS) names(parts bool) []string {
	var l []string
	f.each(func(d *Disk, p *Part) {
		if p == nil || parts {
			l = append(l, nameOf(d, p))
		}
	})
	return l
}

// each calls fn for every disk (p nil) and partition.
func (f *FS) each(fn func(*Disk, *Part)) {
	for i := range f.disks {
		d := &f.disks[i]
		fn(d, nil)
		for j := range d.Parts {
			fn(d, &d.Parts[j])
		}
	}
}

func (f *FS) disk(name string) *Disk {
	for i := range f.disks {
		if f.disks[i].Name == name {
			return &f.disks[i]
		}
	}
	return nil
}

// find is the disk or partition called name.
func (f *FS) find(name string) (*Disk, *Part) {
	var fd *Disk
	var fp *Part
	f.each(func(d *Disk, p *Part) {
		if nameOf(d, p) == name {
			fd, fp = d, p
		}
	})
	return fd, fp
}

func nameOf(d *Disk, p *Part) string {
	if p != nil {
		return p.Name
	}
	return d.Name
}

func pathOf(d *Disk, p *Part) string {
	if p != nil {
		return d.Name + "/" + p.Name
	}
	return d.Name
}

func numberOf(d *Disk, p *Part) string {
	if p != nil {
		return fmt.Sprintf("%d:%d", p.Major, p.Minor)
	}
	return fmt.Sprintf("%d:%d", d.Major, d.Minor)
}

// statFields is d's counters, 17 of them.
func statFields(d *Disk) []uint64 {
	if d.Stats != nil {
		if f := d.Stats(); len(f) == statCount {
			return f
		}
	}
	return make([]uint64, statCount)
}

const statCount = 17 // Linux's stat fields since 5.5: reads, writes, discards, flushes

// statLine is /sys/block/<disk>/stat: each number right-aligned in eight
// columns with a space between, as Linux's "%8lu %8lu ...".
func statLine(f []uint64) string {
	var b strings.Builder
	for i, n := range f {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%8d", n)
	}
	b.WriteByte('\n')
	return b.String()
}

// Diskstats is /proc/diskstats: a line per disk (partitions are not
// counted apart), "%4d %7d %s" and the 17 numbers, as Linux's.
func (f *FS) Diskstats() []byte {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var b strings.Builder
	for i := range f.disks {
		d := &f.disks[i]
		fmt.Fprintf(&b, "%4d %7d %s", d.Major, d.Minor, d.Name)
		for _, n := range statFields(d) {
			fmt.Fprintf(&b, " %d", n)
		}
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// Partitions is /proc/partitions: every disk and partition with its size
// in 1 KiB blocks, in Linux's columns.
func (f *FS) Partitions() []byte {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var b strings.Builder
	b.WriteString("major minor  #blocks  name\n\n")
	f.each(func(d *Disk, p *Part) {
		major, minor, sectors := d.Major, d.Minor, d.Sectors
		if p != nil {
			major, minor, sectors = p.Major, p.Minor, p.Sectors
		}
		fmt.Fprintf(&b, "%4d  %7d %10d %s\n", major, minor, sectors/2, nameOf(d, p))
	})
	return []byte(b.String())
}
