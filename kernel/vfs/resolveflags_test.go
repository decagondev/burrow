package vfs

// resolveflags_test.go - W52-S02, openat2's restrictions on the walker:
// procfs's magic links refused (ELOOP with NoMagicLinks, EXDEV inside a
// root or beneath a start) while its text links ("self") are followed,
// NoSymlinks, Beneath's escapes and NoXDev, and an unrestricted walk
// unchanged.

import (
	"errors"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/fsattr"
)

func procTree(t *testing.T) *VFS {
	t.Helper()
	v := linkTree(t)
	proc := memfs.New()
	n := fsattr.New{Mtime: time.Unix(0, 0)}
	proc.MkdirAll("7/fd", 0o755, n.Mtime)
	proc.Symlink("/a/x", "7/fd/3", n) // a descriptor's link (procfs's are not text; memfs stands in)
	proc.Symlink("/a", "7/cwd", n)
	proc.Symlink("7", "self", n)
	proc.WriteFile("7/status", []byte("Name: t\n"), 0o444, n.Mtime)
	v.Mount("proc", proc, "proc")
	return v
}

func TestResolveFlags(t *testing.T) {
	v := procTree(t)
	for _, c := range []struct {
		raw  string
		c    Caller
		want string
		err  error
	}{
		{"/proc/7/fd/3", Caller{}, "a/x", nil},
		{"/proc/7/fd/3", Caller{Resolve: NoMagicLinks}, "", syscall.ELOOP},
		{"/proc/self/fd/3", Caller{Resolve: NoMagicLinks}, "", syscall.ELOOP},
		{"/proc/7/cwd/x", Caller{Resolve: InRoot}, "", syscall.EXDEV},
		{"/proc/self/status", Caller{Resolve: NoMagicLinks}, "proc/7/status", nil}, // self is text
		{"/ab/f", Caller{Resolve: NoSymlinks}, "", syscall.ELOOP},
		{"/a/b/f", Caller{Resolve: NoSymlinks}, "a/b/f", nil},
		{"/a/b/../x", Caller{Root: "a", Resolve: Beneath}, "a/x", nil},
		{"/a/../a/x", Caller{Root: "a", Resolve: Beneath}, "", syscall.EXDEV},
		{"/a/b/../../ab", Caller{Root: "a", Resolve: Beneath}, "", syscall.EXDEV},
		{"/totmp/t", Caller{Resolve: NoXDev}, "", syscall.EXDEV},
		{"/tmp/back", Caller{Resolve: NoXDev}, "", syscall.EXDEV},
		{"/a/x", Caller{Resolve: NoXDev}, "a/x", nil},
	} {
		got, err := v.ResolveAs(c.raw, true, c.c, nil)
		if !errors.Is(err, c.err) || err == nil && got != c.want {
			t.Errorf("ResolveAs(%q, %+v) = %q, %v; want %q, %v", c.raw, c.c.Resolve, got, err, c.want, c.err)
		}
	}
}
