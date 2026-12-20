package overlay_test

// bug0235_test.go - BUG-0235: a lookup must not walk every layer's whole
// path again for each component. Qt checked thousands of missing icon
// files 7 directories deep in a container, each costing tens of calls into
// the tree (33 ms each on Burrow), and its windows never came. Misses in a
// known directory now cost no tree call, and the overlay's own changes are
// seen at once. Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0235).

import (
	"errors"
	"fmt"
	"io/fs"
	"sync/atomic"
	"testing"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/fs/overlay"
)

// counting is a tree that counts the calls a lookup makes.
type counting struct {
	*memfs.FS
	n atomic.Int64
}

func (c *counting) Lstat(name string) (fs.FileInfo, error) { c.n.Add(1); return c.FS.Lstat(name) }
func (c *counting) Open(name string) (fs.File, error)      { c.n.Add(1); return c.FS.Open(name) }
func (c *counting) Xattr(name, attr string) ([]byte, error) {
	c.n.Add(1)
	return c.FS.Xattr(name, attr)
}

const deep = "share/icons/hicolor/32x32/stock/net"

func TestBUG0235MissesDeepInAnOverlayCostNoTreeCalls(t *testing.T) {
	m := memfs.New()
	for _, d := range []string{"l1", "l2", "up", "wk"} {
		if err := m.MkdirAs(d, as(0, 0o755)); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.MkdirAll("l2/"+deep, 0o755, when); err != nil {
		t.Fatal(err)
	}
	c := &counting{FS: m}
	o, err := overlay.New(c, overlay.Config{Lowers: []string{"l1", "l2"}, Upper: "up", Work: "wk"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.Lstat(deep + "/warm.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a miss = %v", err)
	}
	c.n.Store(0)
	for i := 0; i < 100; i++ {
		if _, err := o.Lstat(fmt.Sprintf("%s/help%d.png", deep, i)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("miss %d = %v", i, err)
		}
	}
	if n := c.n.Load(); n > 10 {
		t.Errorf("100 misses 7 directories deep made %d calls into the tree, want at most 10", n)
	}
	name := deep + "/help5.png"
	if err := o.WriteFileAs(name, []byte("icon"), as(0, 0o644)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, o, name); got != "icon" {
		t.Errorf("a file the overlay made reads %q", got)
	}
	if err := o.Remove(name); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a removed file still looks up: %v", err)
	}
	if err := o.MkdirAs(deep+"/new", as(0, 0o755)); err != nil {
		t.Fatal(err)
	}
	if info, err := o.Lstat(deep + "/new"); err != nil || !info.IsDir() {
		t.Errorf("a directory the overlay made: %v", err)
	}
}
