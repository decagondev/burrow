package overlay_test

// bug0226_test.go - BUG-0226: the overlay made its work directory's own
// "work" directory (mode 0) owned by root, where Linux makes it with the
// mounter's fs ids. A rootless podman (uid 1000 outside its user
// namespace) mounts its container's overlay at the first start; at the
// next start, after a reboot, containers/storage looks inside work/work
// and got EACCES, so `podman start` failed and burrow-apk's container
// worked only until Burrow rebooted (W52-S04).

import (
	"testing"

	"burrow/kernel/fs/overlay"
	"burrow/kernel/fsattr"
)

func TestBUG0226WorkDirOwnedByTheMounter(t *testing.T) {
	m := layers(t)
	c := overlay.Config{Lowers: []string{"l1", "l2"}, Upper: "up", Work: "wk", UID: 1000, GID: 1001}
	if _, err := overlay.New(m, c); err != nil {
		t.Fatal(err)
	}
	info, err := m.Lstat("wk/work")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := fsattr.Of(info)
	if a.UID != 1000 || a.GID != 1001 || info.Mode().Perm() != 0 || !info.IsDir() {
		t.Errorf("wk/work: uid %d gid %d mode %v, want 1000 1001 d---------", a.UID, a.GID, info.Mode())
	}
	// mounted again (the next start), the directory is kept as it is
	c.UID, c.GID = 2000, 2000
	if _, err := overlay.New(m, c); err != nil {
		t.Fatal(err)
	}
	info, _ = m.Lstat("wk/work")
	if a, _ := fsattr.Of(info); a.UID != 1000 {
		t.Errorf("mounted again: wk/work's owner became %d", a.UID)
	}
}
