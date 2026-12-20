package vfs

// bug0229_test.go - BUG-0229: a detached mount went out of the table, so
// a directory descriptor open in it (kept as a path) reached nothing.
// bubblewrap opens /proc first, then pivots twice and detaches the old
// root, and writes its uid map through that descriptor
// (openat(proc_fd, "self")): "open /proc/self failed", in every GTK
// program's image loader in Alpine (W52-S04). On Linux the descriptor keeps
// the detached mount alive; here Detach moves the mounts to a name no
// user path can spell, for the descriptors' paths to follow.

import (
	"strings"
	"testing"
)

func TestBUG0229DetachedMountsStayReachable(t *testing.T) {
	v := tree(t)
	v.Mkdir("tmp/jail")
	if err := v.Bind(".", "tmp/jail", true); err != nil {
		t.Fatal(err)
	}
	hidden, err := v.Detach("tmp/jail")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hidden, "\x00") {
		t.Fatalf("hidden name %q, want one starting with NUL (no user path spells it)", hidden)
	}
	if v.IsMountPoint("tmp/jail") || v.IsMountPoint("tmp/jail/etc/conf.d") {
		t.Errorf("tmp/jail is still a mount point after the detach")
	}
	if got := read(t, v, hidden+"/etc/conf.d/net"); got != "dhcp" {
		t.Errorf("through the detached tree (its submount too): %q", got)
	}
	for _, m := range v.Mounts() {
		if strings.Contains(m.Point, "\x00") {
			t.Errorf("Mounts lists the detached %q", m.Point)
		}
	}
	if !v.IsMountPoint("etc/conf.d") {
		t.Errorf("detach took the source's own submount")
	}
	// a detach of the root on top of "." (crun's and bwrap's
	// pivot_root(".", ".") then umount2(".", MNT_DETACH)) still works
	if _, err := v.Detach("."); err == nil {
		t.Errorf("detach of the namespace's root succeeded")
	}
}
