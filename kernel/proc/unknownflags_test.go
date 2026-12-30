package proc_test

// unknownflags_test.go - BUG-0298: dup3, pipe2, unlinkat, fchownat and
// newfstatat took flags they do not know and went on as if they had not been
// given; Linux says EINVAL, and changes nothing. Docs:
// docs/living/BUGS_AND_MITIGATIONS.md.

import (
	"syscall"
	"testing"
)

func TestBUG0298UnknownFlags(t *testing.T) {
	r, p := permRig(t)
	r.str(p, scratch, "/tmp/flags")
	fd := r.call(p, nrOpen, scratch, 2|oCREAT, 0o644)
	if fd < 0 {
		t.Fatalf("open = %d", fd)
	}
	const cwd = uint64(0xFFFFFF9C)
	einval := -int64(syscall.EINVAL)
	for _, c := range []struct {
		what string
		got  int64
	}{
		{"dup3 O_NONBLOCK", r.call(p, 292, uint64(fd), 20, 0x800)},
		{"pipe2 O_DIRECT", r.call(p, 293, scratch+512, 0x4000)},
		{"pipe2 O_APPEND", r.call(p, 293, scratch+512, 0x400)},
		{"unlinkat 1", r.call(p, 263, cwd, scratch, 1)},
		{"fchownat 1", r.call(p, 260, cwd, scratch, 0, 0, 1)},
		{"newfstatat 1", r.call(p, 262, cwd, scratch, scratch+1024, 1)},
	} {
		if c.got != einval {
			t.Errorf("%s = %d, want -EINVAL", c.what, c.got)
		}
	}
	for _, c := range []struct {
		what string
		got  int64
	}{
		{"dup3 O_CLOEXEC", r.call(p, 292, uint64(fd), 20, 0x80000) - 20},
		{"pipe2 O_CLOEXEC|O_NONBLOCK", r.call(p, 293, scratch+512, 0x80800)},
		{"fchownat AT_SYMLINK_NOFOLLOW", r.call(p, 260, cwd, scratch, 0, 0, 0x100)},
		{"newfstatat AT_NO_AUTOMOUNT", r.call(p, 262, cwd, scratch, scratch+1024, 0x800)},
		{"unlinkat 0", r.call(p, 263, cwd, scratch, 0)},
	} {
		if c.got != 0 {
			t.Errorf("%s = %d, want success", c.what, c.got)
		}
	}
}
