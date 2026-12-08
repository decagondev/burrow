package proc

// mapsync.go - mmap(2)'s MAP_SHARED_VALIDATE (W45-S04): with it Linux
// checks the flags MAP_SHARED ignores, and MAP_SYNC, which only a DAX file
// (persistent memory) takes, is EOPNOTSUPP; Burrow has no DAX file, so it
// always is. Without MAP_SHARED_VALIDATE MAP_SYNC is ignored, as on Linux.
// OpenJDK's MapSyncFail maps an ordinary file with ExtendedMapMode's
// READ_WRITE_SYNC and wants that refusal. Changes no mapping.
// Docs: POSIX_COVERAGE.md (9).

import "syscall"

const (
	mapSharedValidate = 0x03
	mapSync           = 0x80000
)

// mmapValidate is the refusal of flags MAP_SHARED_VALIDATE asks to check.
func mmapValidate(flags uint64) int64 {
	if flags&mapSharedValidate == mapSharedValidate && flags&mapSync != 0 {
		return -int64(syscall.EOPNOTSUPP)
	}
	return 0
}
