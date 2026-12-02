package cgroup

// owner_test.go - W41-S09: a group made by mkdir is its maker's, every
// file; chown of a directory delegates it and its three delegable files,
// while its limit files stay root's; stat shows the owners.

import (
	"io/fs"
	"testing"

	"burrow/kernel/fsattr"
)

func ownerIn(t *testing.T, f FS, name string) (uint32, uint32) {
	t.Helper()
	info, err := fs.Stat(f, name)
	if err != nil {
		t.Fatalf("stat %s: %v", name, err)
	}
	a, _ := fsattr.Of(info)
	return a.UID, a.GID
}

func TestDelegation(t *testing.T) {
	tr := New()
	f := FS{Tree: tr, Base: tr.Root()}
	if err := tr.SetSubtree(tr.Root(), "+pids +memory"); err != nil {
		t.Fatal(err)
	}
	if err := f.MkdirAs("user.slice", fsattr.New{Mode: fs.ModeDir | 0o755}); err != nil {
		t.Fatal(err)
	}
	if err := f.MkdirAs("user.slice/user-1000.slice", fsattr.New{Mode: fs.ModeDir | 0o755}); err != nil {
		t.Fatal(err)
	}
	if err := f.Chown("user.slice/user-1000.slice", 1000, 1000); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"user.slice/user-1000.slice", "user.slice/user-1000.slice/cgroup.procs",
		"user.slice/user-1000.slice/cgroup.subtree_control", "user.slice/user-1000.slice/cgroup.threads"} {
		if u, g := ownerIn(t, f, n); u != 1000 || g != 1000 {
			t.Errorf("%s: %d:%d, want 1000:1000", n, u, g)
		}
	}
	if u, _ := ownerIn(t, f, "user.slice/user-1000.slice/cgroup.kill"); u != 0 {
		t.Errorf("a delegated group's cgroup.kill is %d's, want root's", u)
	}
	if err := f.Chown("user.slice/user-1000.slice/cgroup.kill", 1000, 1000); err == nil {
		t.Errorf("chown of a delegated group's limit file worked")
	}
	if u, _ := ownerIn(t, f, "user.slice"); u != 0 {
		t.Errorf("the parent is %d's, want root's", u)
	}
	// the delegate's own group: every file its own
	if err := f.MkdirAs("user.slice/user-1000.slice/c", fsattr.New{UID: 1000, GID: 1000, Mode: fs.ModeDir | 0o755}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"c", "c/cgroup.procs", "c/cgroup.kill"} {
		if u, _ := ownerIn(t, f, "user.slice/user-1000.slice/"+n); u != 1000 {
			t.Errorf("%s: %d's, want 1000's", n, u)
		}
	}
}
