package block

// numbers.go - the device numbers Linux gives Burrow's disks (W42-S06), for
// /dev's block nodes, /sys/block's dev files, /proc/partitions and
// mountinfo's major:minor, so that lsblk, blkid and findmnt match a mount
// to its disk as on Linux. Burrow opens a disk by its name, never by
// number: the numbers only describe. IDE takes 3 and 22 with 64 minors a
// disk, SCSI (and AHCI's sd*) 8 with 16, virtio-blk 253 with 16 (Linux's
// is allocated at run time; 253 is what it usually gets), NVMe 259 with 16
// a namespace (Linux hands its minors out in order), and the USB sticks,
// which Burrow calls ub*, 180 with 8 as Linux's old ub driver did.
// Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md (S06).

import (
	"strconv"
	"strings"
)

// Number is the major, the first minor and the minors per disk of the disk
// called name; ok is false for a name no rule covers.
func Number(name string) (major, minor, perDisk uint32, ok bool) {
	letter := func(prefix string) (int, bool) {
		rest, found := strings.CutPrefix(name, prefix)
		if !found || len(rest) != 1 || rest[0] < 'a' || rest[0] > 'z' {
			return 0, false
		}
		return int(rest[0] - 'a'), true
	}
	if i, found := letter("hd"); found {
		return [2]uint32{3, 22}[min(i/2, 1)], uint32(i%2) * 64, 64, i < 4
	}
	for _, r := range []struct {
		prefix         string
		major, perDisk uint32
	}{{"sd", 8, 16}, {"vd", 253, 16}, {"ub", 180, 8}} {
		if i, found := letter(r.prefix); found {
			return r.major, uint32(i) * r.perDisk, r.perDisk, true
		}
	}
	if rest, found := strings.CutPrefix(name, "nvme"); found { // nvme<c>n<ns>
		c, ns, cut := strings.Cut(rest, "n")
		ci, err1 := strconv.Atoi(c)
		ni, err2 := strconv.Atoi(ns)
		if cut && err1 == nil && err2 == nil && ci >= 0 && ni >= 1 {
			return 259, uint32(ci*16+ni-1) * 16, 16, true
		}
	}
	return 0, 0, 0, false
}
