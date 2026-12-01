package overlay_test

// vfs_test.go - an overlay mounted in a VFS whose own directories are its
// layers (W41-S03), as mount -t overlay makes it: reads and writes through
// the VFS, the copy in the upper layer, the options parsed.

import (
	"testing"

	"burrow/kernel/fs/overlay"
	"burrow/kernel/vfs"
)

var _ overlay.Tree = (*vfs.VFS)(nil)

func TestMountedInAVFS(t *testing.T) {
	v := vfs.New()
	v.Mount(".", layers(t), "tmpfs")
	o, err := overlay.New(v, overlay.Config{Lowers: []string{"l1", "l2"}, Upper: "up", Work: "wk"})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Mkdir("merged"); err != nil {
		t.Fatal(err)
	}
	if err := v.Mount("merged", o, "overlay"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, v, "merged/d/y"); got != "y2" {
		t.Errorf("merged/d/y = %q", got)
	}
	if err := v.WriteFileAs("merged/d/y", []byte("new"), as(0, 0o644)); err != nil {
		t.Fatal(err)
	}
	if read(t, v, "merged/d/y") != "new" || read(t, v, "up/d/y") != "new" || read(t, v, "l2/d/y") != "y2" {
		t.Errorf("after a write: merged %q, upper %q, lower %q", read(t, v, "merged/d/y"), read(t, v, "up/d/y"), read(t, v, "l2/d/y"))
	}
	if err := v.Remove("merged/a"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Lstat("merged/a"); err == nil {
		t.Error("merged/a is still there")
	}
}

func TestParseOptions(t *testing.T) {
	o, err := overlay.ParseOptions(`lowerdir=l/A:l/B\:c,upperdir=u,workdir=w,index=off,userxattr,redirect_dir=off`)
	if err != nil || len(o.Lowers) != 2 || o.Lowers[1] != "l/B:c" || o.Upper != "u" || o.Work != "w" || !o.UserXattr {
		t.Errorf("%+v, %v", o, err)
	}
	for _, bad := range []string{"upperdir=u,workdir=w", "lowerdir=a,upperdir=u", "lowerdir=a,frob", "lowerdir=a::b"} {
		if _, err := overlay.ParseOptions(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
