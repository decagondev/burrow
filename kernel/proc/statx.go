package proc

// statx.go - struct statx from a struct stat (W14-S03): the fields statx
// shares with stat, its times with their nanoseconds and its device
// numbers split into major and minor (BUG-0092: libuv, so Node, reads
// stat through statx, and compares dev and ino). Never reads a file.
// Docs: docs/02-architecture/POSIX_COVERAGE.md (332).

import "encoding/binary"

// statx converts a struct stat into a struct statx.
func statx(st []byte) []byte {
	le := binary.LittleEndian
	x := make([]byte, statxBytes)
	le.PutUint32(x[0:], statxBasicStats)
	le.PutUint32(x[4:], uint32(le.Uint64(st[56:])))              // blksize
	le.PutUint32(x[16:], uint32(le.Uint64(st[16:])))             // nlink
	le.PutUint32(x[20:], le.Uint32(st[28:]))                     // uid
	le.PutUint32(x[24:], le.Uint32(st[32:]))                     // gid
	le.PutUint16(x[28:], uint16(le.Uint32(st[24:])))             // mode
	le.PutUint64(x[32:], le.Uint64(st[8:]))                      // ino
	le.PutUint64(x[40:], le.Uint64(st[48:]))                     // size
	le.PutUint64(x[48:], le.Uint64(st[64:]))                     // blocks
	for _, t := range [][2]int{{64, 72}, {96, 104}, {112, 88}} { // atime, ctime, mtime
		le.PutUint64(x[t[0]:], le.Uint64(st[t[1]:]))
		le.PutUint32(x[t[0]+8:], uint32(le.Uint64(st[t[1]+8:])))
	}
	for _, d := range [][2]int{{128, 40}, {136, 0}} { // stx_rdev_*, stx_dev_* from st_rdev, st_dev (BUG-0092: they were 0)
		dev := le.Uint64(st[d[1]:])
		le.PutUint32(x[d[0]:], uint32(dev>>8&0xfff|dev>>32&^0xfff)) // major, as glibc's gnu_dev_major
		le.PutUint32(x[d[0]+4:], uint32(dev&0xff|dev>>12&^0xff))    // minor
	}
	return x
}
