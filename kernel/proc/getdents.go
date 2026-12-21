package proc

// getdents.go - W52-S06: the old getdents (78), which Firefox ESR's
// processes call beside getdents64: the same listing as getdents64
// (fdcalls.go) in struct linux_dirent, whose type byte is the record's
// last. Never a different order or position from getdents64's.
// Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"io/fs"
)

const sysGetdents = 78

func init() {
	table[sysGetdents] = func(p *Process, a [6]uint64) (int64, bool) { return p.getdents(a, dirent) }
}

// dirent: struct linux_dirent { u64 ino; u64 off; u16 reclen; char name[]; char pad; char type; }
func dirent(ino, off uint64, e fs.DirEntry) []byte {
	rec := (18 + len(e.Name()) + 2 + 7) &^ 7
	b := make([]byte, rec)
	binary.LittleEndian.PutUint64(b[0:], ino)
	binary.LittleEndian.PutUint64(b[8:], off)
	binary.LittleEndian.PutUint16(b[16:], uint16(rec))
	copy(b[18:], e.Name())
	b[rec-1] = direntType(e.Type())
	return b
}
