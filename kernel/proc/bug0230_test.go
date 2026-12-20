package proc_test

import (
	"syscall"
	"testing"
)

// BUG-0230: glycin, GTK's image loader since Alpine 3.25, hands each image
// over in a memfd it seals (F_SEAL_SHRINK|F_SEAL_GROW while it writes,
// F_SEAL_WRITE|F_SEAL_SEAL after), and fcntl knew no seals: EINVAL, "Failed
// to allocate memory", and ristretto aborted on its first icon. The seals
// as Linux keeps them: what each refuses, EBUSY for F_SEAL_WRITE while a
// writable shared mapping stays, F_SEAL_SEAL ending all change, and an
// object made without MFD_ALLOW_SEALING sealed with F_SEAL_SEAL.
func TestBUG0230MemfdSeals(t *testing.T) {
	const (
		fcntl, addSeals, getSeals = 72, 1033, 1034
		sealSeal, sealShrink      = 1, 2
		sealGrow, sealWrite       = 4, 8
		eperm, ebusy, eacces      = -int64(syscall.EPERM), -int64(syscall.EBUSY), -int64(syscall.EACCES)
	)
	r := newRig(t)
	p := r.spawn()
	fd := uint64(r.call(p, 319, r.str(p, scratch, "glycin-frame"), 3)) // MFD_CLOEXEC|MFD_ALLOW_SEALING
	check := func(what string, got, want int64) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %d, want %d", what, got, want)
		}
	}
	check("F_GET_SEALS of a fresh memfd", r.call(p, fcntl, fd, getSeals), 0)
	check("ftruncate", r.call(p, 77, fd, 8192), 0)
	m := uint64(r.call(p, 9, 0, 8192, 3, 0x01, fd, 0)) // PROT_READ|PROT_WRITE, MAP_SHARED
	check("F_SEAL_WRITE while mapped writable", r.call(p, fcntl, fd, addSeals, sealWrite), ebusy)
	check("F_SEAL_SHRINK|F_SEAL_GROW", r.call(p, fcntl, fd, addSeals, sealShrink|sealGrow), 0)
	check("ftruncate shorter", r.call(p, 77, fd, 4096), eperm)
	check("ftruncate longer", r.call(p, 77, fd, 16384), eperm)
	check("fallocate past the end", r.call(p, 285, fd, 0, 8192, 4096), eperm)
	r.str(p, m, "pixels")
	check("pwrite inside", r.call(p, 18, fd, m, 6, 100), 6)
	check("pwrite past the end", r.call(p, 18, fd, m, 6, 8190), eperm)
	check("munmap", r.call(p, 11, m, 8192), 0)
	check("F_SEAL_WRITE|F_SEAL_SEAL", r.call(p, fcntl, fd, addSeals, sealWrite|sealSeal), 0)
	check("F_GET_SEALS", r.call(p, fcntl, fd, getSeals), sealSeal|sealShrink|sealGrow|sealWrite)
	check("pwrite after F_SEAL_WRITE", r.call(p, 18, fd, scratch, 6, 0), eperm)
	check("writable MAP_SHARED after F_SEAL_WRITE", r.call(p, 9, 0, 8192, 3, 0x01, fd, 0), eperm)
	ro := uint64(r.call(p, 9, 0, 8192, 1, 0x01, fd, 0)) // PROT_READ
	if got := string(read(p, ro+100, 6)); got != "pixels" {
		t.Errorf("the sealed memfd reads %q", got)
	}
	check("mprotect to write", r.call(p, 10, ro, 8192, 3), eacces)
	check("a seal after F_SEAL_SEAL", r.call(p, fcntl, fd, addSeals, 0x10), eperm)
	check("unknown seal bits", r.call(p, fcntl, uint64(r.call(p, 319, scratch, 2)), addSeals, 0x100), -int64(syscall.EINVAL))

	plain := uint64(r.call(p, 319, scratch, 0))
	check("F_GET_SEALS without MFD_ALLOW_SEALING", r.call(p, fcntl, plain, getSeals), sealSeal)
	check("F_ADD_SEALS without MFD_ALLOW_SEALING", r.call(p, fcntl, plain, addSeals, sealGrow), eperm)
	noexec := uint64(r.call(p, 319, scratch, 8)) // MFD_NOEXEC_SEAL: sealing allowed, F_SEAL_EXEC set
	check("F_GET_SEALS with MFD_NOEXEC_SEAL", r.call(p, fcntl, noexec, getSeals), 0x20)
	check("MFD_EXEC|MFD_NOEXEC_SEAL", r.call(p, 319, scratch, 0x18), -int64(syscall.EINVAL))
	r.call(p, 22, scratch+512) // a pipe: no seals at all
	check("F_GET_SEALS of a pipe", r.call(p, fcntl, uint64(read(p, scratch+512, 1)[0]), getSeals), -int64(syscall.EINVAL))
}
