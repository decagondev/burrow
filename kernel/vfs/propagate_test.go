package vfs

// propagate_test.go - W41-S04's shared subtrees, the cases Linux's
// Documentation/filesystems/sharedsubtree.rst walks through: shared to
// shared both ways, shared to slave and not back, private, unbindable
// refused and left out of a recursive bind, a whole tree copied, unmounts
// carried, peers across views, a slave view, mountinfo's numbers, and
// pivot_root refusing a shared parent.

import (
	"errors"
	"io/fs"
	"syscall"
	"testing"

	"burrow/kernel/fs/memfs"
)

// sharedPair is tmp/s, a memfs with directories x, y and z, made shared,
// and its bind (a peer) at tmp/p.
func sharedPair(t *testing.T) *VFS {
	t.Helper()
	v := tree(t)
	v.Mkdir("tmp/s")
	v.Mkdir("tmp/p")
	s := memfs.New()
	for _, d := range []string{"x", "y", "z", "w"} {
		s.MkdirAll(d, 0o755, t0)
	}
	must(t, v.MountOver("tmp/s", s, "tmpfs", "none", 0))
	must(t, v.SetPropagation("tmp/s", Shared, false))
	must(t, v.Bind("tmp/s", "tmp/p", false))
	return v
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// marked mounts a memfs holding a file named mark at point.
func marked(t *testing.T, v *VFS, point, mark string) {
	t.Helper()
	m := memfs.New()
	m.WriteFile(mark, []byte(mark), 0o644, t0)
	must(t, v.MountOver(point, m, "tmpfs", "none", 0))
}

func sees(v *VFS, name string) bool {
	_, err := fs.Stat(v, name)
	return err == nil
}

func TestSharedPeersBothWays(t *testing.T) {
	v := sharedPair(t)
	marked(t, v, "tmp/s/x", "one")
	if !sees(v, "tmp/p/x/one") {
		t.Errorf("a mount below a shared mount is not below its peer")
	}
	marked(t, v, "tmp/p/y", "two")
	if !sees(v, "tmp/s/y/two") {
		t.Errorf("a mount below the peer is not below the first")
	}
	must(t, v.Unmount("tmp/s/x", false))
	if sees(v, "tmp/p/x/one") {
		t.Errorf("an unmount was not carried to the peer")
	}
	for _, m := range v.Mounts() {
		if m.Point == "/tmp/p/y" && m.Group == 0 {
			t.Errorf("a mount below a shared mount is not shared: %+v", m)
		}
	}
}

func TestSlaveReceivesAndSendsNothing(t *testing.T) {
	v := sharedPair(t)
	v.Mkdir("tmp/v")
	must(t, v.Bind("tmp/s", "tmp/v", false))
	must(t, v.SetPropagation("tmp/v", Slave, false))
	marked(t, v, "tmp/s/z", "down")
	if !sees(v, "tmp/v/z/down") {
		t.Errorf("a slave did not receive its master's mount")
	}
	marked(t, v, "tmp/v/w", "up")
	if sees(v, "tmp/s/w/up") || sees(v, "tmp/p/w/up") {
		t.Errorf("a slave's mount went back to its master")
	}
	var group, master int
	for _, m := range v.Mounts() {
		switch m.Point {
		case "/tmp/s":
			group = m.Group
		case "/tmp/v":
			master = m.Master
			if m.Group != 0 {
				t.Errorf("a slave stayed shared: %+v", m)
			}
		}
	}
	if group == 0 || master != group {
		t.Errorf("slave's master %d, the group %d", master, group)
	}
	must(t, v.SetPropagation("tmp/v", Private, false))
	must(t, v.Unmount("tmp/s/z", true))
	marked(t, v, "tmp/s/z", "again")
	if sees(v, "tmp/v/z/again") {
		t.Errorf("a private mount received a mount")
	}
}

func TestSlaveOfALoneMountIsPrivate(t *testing.T) {
	v := tree(t)
	v.Mkdir("tmp/s")
	must(t, v.MountOver("tmp/s", memfs.New(), "tmpfs", "none", 0))
	must(t, v.SetPropagation("tmp/s", Shared, false))
	must(t, v.SetPropagation("tmp/s", Slave, false))
	for _, m := range v.Mounts() {
		if m.Point == "/tmp/s" && (m.Group != 0 || m.Master != 0) {
			t.Errorf("a slave of nothing: %+v", m)
		}
	}
}

func TestUnbindable(t *testing.T) {
	v := tree(t)
	v.Mkdir("tmp/u")
	v.Mkdir("tmp/u2")
	v.Mkdir("tmp/r")
	u := memfs.New()
	u.MkdirAll("in", 0o755, t0)
	must(t, v.MountOver("tmp/u", u, "tmpfs", "none", 0))
	marked(t, v, "tmp/u/in", "deep")
	must(t, v.SetPropagation("tmp/u/in", Unbindable, false))
	if err := v.Bind("tmp/u/in", "tmp/u2", false); !errors.Is(err, syscall.EINVAL) {
		t.Errorf("bind of an unbindable mount: %v", err)
	}
	must(t, v.Bind("tmp/u", "tmp/r", true))
	if !sees(v, "tmp/r/in") || sees(v, "tmp/r/in/deep") {
		t.Errorf("a recursive bind took an unbindable mount along")
	}
}

func TestRecursiveBindCopiesTheTree(t *testing.T) {
	v := sharedPair(t)
	v.Mkdir("tmp/src")
	src := memfs.New()
	src.MkdirAll("sub", 0o755, t0)
	must(t, v.MountOver("tmp/src", src, "tmpfs", "none", 0))
	marked(t, v, "tmp/src/sub", "leaf")
	must(t, v.Bind("tmp/src", "tmp/s/x", true))
	if !sees(v, "tmp/p/x/sub/leaf") {
		t.Errorf("a recursive bind below a shared mount did not reach the peer whole")
	}
	if n := count(v, "/tmp/p/x/sub"); n != 1 {
		t.Errorf("the peer has %d copies of the submount, want 1", n)
	}
	must(t, v.Unmount("tmp/s/x", true))
	if sees(v, "tmp/p/x/sub") {
		t.Errorf("a detached tree stayed below the peer")
	}
}

func count(v *VFS, point string) int {
	n := 0
	for _, m := range v.Mounts() {
		if m.Point == point {
			n++
		}
	}
	return n
}

func TestPeersAcrossViews(t *testing.T) {
	v := sharedPair(t)
	n := v.NewView() // unshare -m: the copies are peers
	marked(t, n, "tmp/s/x", "fromnew")
	if !sees(v, "tmp/s/x/fromnew") || !sees(v, "tmp/p/x/fromnew") {
		t.Errorf("a mount in the new view did not reach the first")
	}
	must(t, n.SetPropagation(".", Slave, true)) // --propagation slave
	marked(t, v, "tmp/s/y", "fromold")
	if !sees(n, "tmp/s/y/fromold") {
		t.Errorf("a slave view did not receive")
	}
	marked(t, n, "tmp/s/z", "back")
	if sees(v, "tmp/s/z/back") {
		t.Errorf("a slave view sent a mount back")
	}
}

func TestPivotRootRefusesSharedParent(t *testing.T) {
	v := tree(t)
	v.Mkdir("tmp/new")
	v.Mkdir("tmp/new/old")
	must(t, v.MountOver("tmp/new", memfs.New(), "tmpfs", "none", 0))
	must(t, v.SetPropagation("tmp", Shared, false))
	n := v.NewView()
	if err := n.PivotRoot("tmp/new", "tmp/new"); !errors.Is(err, syscall.EINVAL) {
		t.Errorf("pivot_root below a shared mount: %v", err)
	}
	must(t, n.SetPropagation(".", Private, true))
	if err := n.PivotRoot("tmp/new", "tmp/new"); err != nil {
		t.Errorf("pivot_root after rprivate: %v", err)
	}
}
