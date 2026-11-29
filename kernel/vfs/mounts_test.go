package vfs

// mounts_test.go - W39-S01's mount table: binds of a directory and a file,
// a recursive bind, stacked mounts, read-only remounts, unmounting with and
// without MNT_DETACH, and the walker's root (chroot).

import (
	"errors"
	"io/fs"
	"syscall"
	"testing"

	"burrow/kernel/fs/memfs"
)

func read(t *testing.T, v *VFS, name string) string {
	t.Helper()
	b, err := fs.ReadFile(v, name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(b)
}

func TestBindDirectoryAndFile(t *testing.T) {
	v := tree(t)
	v.WriteFile("tmp/a", []byte("A"))
	v.Mkdir("tmp/sub")
	v.WriteFile("tmp/sub/b", []byte("B"))
	if err := v.Bind("tmp/sub", "etc/conf.d", false); err != nil {
		t.Fatal(err)
	}
	if got := read(t, v, "etc/conf.d/b"); got != "B" {
		t.Errorf("through the bind: %q", got)
	}
	if err := v.WriteFile("etc/conf.d/c", []byte("C")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, v, "tmp/sub/c"); got != "C" {
		t.Errorf("a write through the bind lands in the source: %q", got)
	}
	if err := v.Bind("tmp/a", "etc/motd", false); err != nil {
		t.Fatal(err)
	}
	if got := read(t, v, "etc/motd"); got != "A" {
		t.Errorf("a file bind: %q", got)
	}
	if st, err := fs.Stat(v, "etc/motd"); err != nil || !st.Mode().IsRegular() {
		t.Errorf("a file bind is a file: %v %v", st, err) // keeping its own name and interfaces (ReadAt)
	}
	f, _ := v.Open("etc/motd")
	if _, isDir := f.(fs.ReadDirFile); isDir {
		t.Errorf("a bound file opens as a directory")
	}
	if err := v.Unmount("etc/conf.d", false); err != nil {
		t.Fatal(err)
	}
	if got := read(t, v, "etc/conf.d/net"); got != "dhcp" {
		t.Errorf("the older mount again after unmount: %q", got)
	}
}

func TestReadOnlyRemount(t *testing.T) {
	v := tree(t)
	v.Mkdir("tmp/w")
	if err := v.Bind("tmp/w", "etc/conf.d", false); err != nil {
		t.Fatal(err)
	}
	if err := v.SetMountFlags("etc/conf.d", ReadOnly|NoExec); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{v.WriteFile("etc/conf.d/x", nil), v.Mkdir("etc/conf.d/d"),
		v.Chmod("etc/conf.d", 0o700), v.Chtimes("etc/conf.d", t0, t0)} {
		if !errors.Is(err, syscall.EROFS) {
			t.Errorf("through a read-only bind: %v, want EROFS", err)
		}
	}
	if err := v.WriteFile("tmp/w/x", []byte("ok")); err != nil {
		t.Errorf("the source stays writable: %v", err)
	}
	if f := v.FlagsOf("etc/conf.d/x"); f != ReadOnly|NoExec {
		t.Errorf("FlagsOf = %v", f)
	}
	var found bool
	for _, m := range v.Mounts() {
		if m.Point == "/etc/conf.d" && m.ID != 0 {
			found = m.ReadOnly && m.Root == "/w" && m.Flags.Names() == "ro,noexec"
		}
	}
	if !found {
		t.Errorf("Mounts = %+v", v.Mounts())
	}
}

func TestRecursiveBindAndDetach(t *testing.T) {
	v := tree(t)
	v.Mkdir("tmp/jail")
	if err := v.Bind(".", "tmp/jail", true); err != nil {
		t.Fatal(err)
	}
	if got := read(t, v, "tmp/jail/etc/conf.d/net"); got != "dhcp" {
		t.Errorf("a submount taken along: %q", got)
	}
	if err := v.Unmount("tmp/jail", false); !errors.Is(err, syscall.EBUSY) {
		t.Errorf("unmount with mounts below = %v, want EBUSY", err)
	}
	if err := v.Unmount("tmp/jail", true); err != nil {
		t.Fatal(err)
	}
	if v.IsMountPoint("tmp/jail/etc/conf.d") || v.IsMountPoint("tmp/jail") {
		t.Errorf("detach left %+v", v.Mounts())
	}
	if !v.IsMountPoint("etc/conf.d") {
		t.Errorf("detach took the source's own submount")
	}
	if err := v.Unmount("tmp/nothing", false); !errors.Is(err, syscall.EINVAL) {
		t.Errorf("unmount of no mount = %v", err)
	}
	if err := v.Unmount(".", true); !errors.Is(err, syscall.EBUSY) {
		t.Errorf("unmount of the root = %v", err)
	}
}

func TestStackedMount(t *testing.T) {
	v := tree(t)
	top := memfs.New()
	top.WriteFile("only-top", nil, 0o644, t0)
	if err := v.MountOver("tmp", top, "tmpfs", "none", NoSuid); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(v, "tmp/only-top"); err != nil {
		t.Errorf("the newest mount hides the older: %v", err)
	}
	if v.FlagsOf("tmp/x") != NoSuid {
		t.Errorf("flags of the top mount")
	}
	v.Unmount("tmp", false)
	if _, err := fs.Stat(v, "tmp/only-top"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("after unmount the older is back: %v", err)
	}
}

func TestResolveUnderRoot(t *testing.T) {
	v := tree(t)
	v.Mkdir("tmp/r")
	v.Mkdir("tmp/r/etc")
	v.WriteFile("tmp/r/etc/motd", []byte("inside"))
	if err := v.Symlink("/etc/motd", "tmp/r/abs", NewFile{Mode: 0o777}); err != nil {
		t.Fatal(err)
	}
	if err := v.Symlink("../../../..", "tmp/r/up", NewFile{Mode: 0o777}); err != nil {
		t.Fatal(err)
	}
	c := Caller{Root: "tmp/r"}
	for raw, want := range map[string]string{
		"tmp/r/../../..":      "tmp/r",
		"tmp/r/abs":           "tmp/r/etc/motd",
		"tmp/r/up/etc/motd":   "tmp/r/etc/motd",
		"tmp/r/etc/../../etc": "tmp/r/etc",
	} {
		got, err := v.ResolveAs(raw, true, c, nil)
		if err != nil || got != want {
			t.Errorf("ResolveAs(%q) under tmp/r = %q, %v; want %q", raw, got, err, want)
		}
	}
	if got := c.Sees("/tmp/r/etc"); got != "/etc" {
		t.Errorf("Sees = %q", got)
	}
	if got := c.Sees("/tmp"); got != "/tmp" {
		t.Errorf("Sees outside = %q", got)
	}
}

type countSync struct {
	*memfs.FS
	n *int
}

func (c countSync) Sync() error { *c.n++; return nil }

func TestViewsAndPivot(t *testing.T) { // W39-S02
	v := tree(t)
	n := 0
	w := v.NewView()
	if err := w.MountOver("tmp", countSync{memfs.New(), &n}, "tmpfs", "none", 0); err != nil {
		t.Fatal(err)
	}
	if v.FlagsOf("tmp") != 0 || len(v.Mounts()) == len(w.Mounts()) {
		t.Errorf("a mount in one view is seen in the other")
	}
	if err := v.Sync(); err != nil || n != 1 {
		t.Errorf("Sync from the first view reached the other's file system %d times, %v", n, err)
	}
	w.Mkdir("tmp/old")
	if err := w.PivotRoot("tmp", "tmp/old"); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(w, "old/etc/motd"); err != nil {
		t.Errorf("the old root below put_old: %v", err)
	}
	if err := w.Unmount("old", true); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(w, "old/etc/motd"); err == nil {
		t.Errorf("the old root after its unmount")
	}
	if _, err := fs.Stat(v, "etc/motd"); err != nil {
		t.Errorf("the first view is unchanged: %v", err)
	}
	if err := w.PivotRoot("nowhere", "nowhere"); !errors.Is(err, syscall.EINVAL) {
		t.Errorf("pivot onto no mount = %v", err)
	}
}
