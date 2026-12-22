package overlay_test

// bug0263_test.go - BUG-0263: a lookup in a container cost 2 ms. Opening an
// overlay's directory listed it and read every entry's inode, and the VFS
// describes a name by opening it, so every path walk listed the container's
// whole root. Opening or describing a directory must list nothing, and a
// directory looked up again costs one call into the tree, not one or two
// per layer. Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0263).

import (
	"fmt"
	"io/fs"
	"testing"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/fs/overlay"
	"burrow/kernel/vfs"
)

func TestBUG0263DescribingADirectoryListsNothing(t *testing.T) {
	m := memfs.New()
	for _, d := range []string{"l1/usr/lib", "l2/usr/lib", "up", "wk"} {
		if err := m.MkdirAll(d, 0o755, when); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 50; i++ {
		if err := m.WriteFile(fmt.Sprintf("l2/usr/lib/lib%d.so", i), nil, 0o644, when); err != nil {
			t.Fatal(err)
		}
	}
	c := &counting{FS: m}
	o, err := overlay.New(c, overlay.Config{Lowers: []string{"l1", "l2"}, Upper: "up", Work: "wk"})
	if err != nil {
		t.Fatal(err)
	}
	v := vfs.New()
	if err := v.Mount(".", o, "overlay"); err != nil {
		t.Fatal(err)
	}
	if err := v.Mount("proc", memfs.New(), "proc"); err != nil { // a container's root has mounts in it
		t.Fatal(err)
	}
	resolve := func() {
		t.Helper()
		if _, err := v.Resolve("/usr/lib", true, nil); err != nil {
			t.Fatal(err)
		}
		if info, err := fs.Stat(v, "usr/lib"); err != nil || !info.IsDir() || info.Name() != "lib" {
			t.Fatalf("usr/lib = %v, %v", info, err)
		}
	}
	resolve()
	c.n.Store(0)
	for i := 0; i < 100; i++ {
		resolve()
	}
	if n := c.n.Load(); n > 500 { // the root, usr and lib, then lib again
		t.Errorf("100 lookups of usr/lib made %d calls into the tree, want at most 500", n)
	}
	c.n.Store(0)
	d, err := o.Open("usr/lib")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if n := c.n.Load(); n > 2 {
		t.Errorf("opening a directory made %d calls into the tree", n)
	}
	es, err := d.(fs.ReadDirFile).ReadDir(-1)
	if err != nil || len(es) != 50 {
		t.Errorf("its listing: %d entries, %v", len(es), err)
	}
}

// A directory's layers are kept from its first lookup: a change of them
// must be seen at once, a lower one alone made again above it included.
func TestBUG0263KeptLayersFollowChanges(t *testing.T) {
	m := memfs.New()
	for _, d := range []string{"l1/etc/apk", "up", "wk"} {
		if err := m.MkdirAll(d, 0o755, when); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.WriteFile("l1/etc/apk/arch", []byte("x"), 0o644, when); err != nil {
		t.Fatal(err)
	}
	o, err := overlay.New(m, overlay.Config{Lowers: []string{"l1"}, Upper: "up", Work: "wk"})
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	look := func(name string) error { _, err := o.Lstat(name); return err }
	must(look("etc/apk"))
	must(look("etc/apk"))
	must(o.WriteFileAs("etc/apk/world", []byte("w"), as(0, 0o644))) // etc/apk is merged now
	must(look("etc/apk/world"))
	must(look("etc/apk/arch"))
	must(o.Chmod("etc/apk", 0o700))
	if info, err := o.Lstat("etc/apk"); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("after chmod: %v, %v", info, err)
	}
	must(o.Remove("etc/apk/world"))
	must(o.Remove("etc/apk/arch"))
	must(o.Remove("etc/apk"))
	if err := look("etc/apk"); err == nil {
		t.Error("a removed directory still looks up")
	}
	must(o.MkdirAs("etc/apk", as(0, 0o755))) // opaque: the lower one stays hidden
	must(look("etc/apk"))
	if err := look("etc/apk/arch"); err == nil {
		t.Error("a name of the directory removed shows in the one made again")
	}
	if err := o.Rename("etc", "etc2"); err == nil {
		t.Error("a merged directory was renamed")
	}
}
