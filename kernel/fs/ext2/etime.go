package ext2

// etime.go - an inode's times with their nanoseconds (BUG-0157): ext4's
// extra fields, which Linux keeps on an ext2 volume too when its inodes are
// larger than revision 0's (the ext4 driver, which mounts ext2 on most
// distributions): i_ctime_extra, i_mtime_extra and i_atime_extra after
// i_extra_isize, each the nanoseconds shifted left by 2 over 2 epoch bits
// that extend the signed 32-bit seconds past 2038. A field counts only when
// i_extra_isize covers it; a revision-0 inode keeps whole seconds. The JDK's
// zip cache tells a file rewritten in the same second from the old one by
// its modification time. Must never write past i_extra_isize.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0157).

import (
	"encoding/binary"
	"time"
)

const (
	iCtimeExtra = 132 // offsets in the inode; each needs i_extra_isize >= offset + 4 - 128
	iMtimeExtra = 136
	iAtimeExtra = 140
)

// etime is one of an inode's times: the seconds of the base inode and the
// nanoseconds of its extra field (0 where there is none).
type etime struct {
	s     uint32
	ns    uint32
	epoch uint32 // how many times 2^32 seconds later, 0 to 3
}

// etimeOf is t as an inode keeps it: 1901 to 2446 where it has the extra
// fields, else to 2038.
func etimeOf(t time.Time) etime {
	s := t.Unix()
	return etime{s: uint32(s), ns: uint32(t.Nanosecond()), epoch: uint32((s-int64(int32(s)))>>32) & 3}
}

// unix is the time an inode's field says.
func unix(t etime) time.Time {
	return time.Unix(int64(int32(t.s))+int64(t.epoch)<<32, int64(t.ns)).UTC()
}

// extraCovers says whether an inode b of its full size, whose i_extra_isize
// is set, has room for the 4-byte field at off.
func extraCovers(b []byte, off int) bool {
	if len(b) <= oldInodeSize+2 {
		return false
	}
	isize := int(binary.LittleEndian.Uint16(b[iExtraIsize:]))
	return off+4 <= oldInodeSize+isize && off+4 <= len(b)
}

// readExtraTimes fills the nanoseconds of in's times from b, where covered.
func readExtraTimes(in *inode, b []byte) {
	for off, t := range map[int]*etime{iCtimeExtra: &in.ctime, iMtimeExtra: &in.mtime, iAtimeExtra: &in.atime} {
		if extraCovers(b, off) {
			x := binary.LittleEndian.Uint32(b[off:])
			t.ns, t.epoch = x>>2, x&3
			if t.ns >= 1e9 { // not a time e2fsck would keep: whole seconds
				t.ns = 0
			}
		}
	}
}

// putExtraTimes writes the nanoseconds of in's times into b, where covered.
func putExtraTimes(in *inode, b []byte) {
	for off, t := range map[int]etime{iCtimeExtra: in.ctime, iMtimeExtra: in.mtime, iAtimeExtra: in.atime} {
		if extraCovers(b, off) {
			binary.LittleEndian.PutUint32(b[off:], t.ns<<2|t.epoch)
		}
	}
}
