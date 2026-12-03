package overlay_test

// blocks_test.go - W41-S10, BUG-0146: an overlay file opened to be written
// in place is copied up and its upper copy opened by the tree; a lower
// layer's file is never opened so; a tree that cannot open blocks says so
// (errors.ErrUnsupported), and the caller writes the whole file.

import (
	"errors"
	"testing"

	"burrow/kernel/fs/overlay"
	"burrow/kernel/fsattr"
	"burrow/kernel/vfs"
)

// blockTree is a VFS that records which names were opened in place.
type blockTree struct {
	*vfs.VFS
	opened []string
}

type nopBlocks struct{}

func (nopBlocks) Size() (int64, error)                   { return 0, nil }
func (nopBlocks) ReadAt([]byte, int64) (int, error)      { return 0, nil }
func (nopBlocks) WriteAt(p []byte, _ int64) (int, error) { return len(p), nil }
func (nopBlocks) Truncate(int64) error                   { return nil }

func (b *blockTree) OpenBlocks(name string) (fsattr.BlockFile, error) {
	b.opened = append(b.opened, name)
	return nopBlocks{}, nil
}

func TestBug0146OverlayOpensUpperBlocks(t *testing.T) {
	v := vfs.New()
	v.Mount(".", layers(t), "tmpfs")
	tree := &blockTree{VFS: v}
	o, err := overlay.New(tree, overlay.Config{Lowers: []string{"l1", "l2"}, Upper: "up", Work: "wk"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.OpenBlocks("d/y"); err != nil {
		t.Fatal(err)
	}
	if len(tree.opened) != 1 || tree.opened[0] != "up/d/y" {
		t.Errorf("opened in place: %q, want the upper copy up/d/y", tree.opened)
	}
	if got := read(t, v, "up/d/y"); got != "y2" {
		t.Errorf("the upper copy = %q, want the lower file's y2", got)
	}
	if got := read(t, v, "l2/d/y"); got != "y2" {
		t.Errorf("the lower file = %q", got)
	}
	if _, err := o.OpenBlocks("d/none"); err == nil {
		t.Error("a missing name opened")
	}
	plain, err := overlay.New(v, overlay.Config{Lowers: []string{"l1", "l2"}, Upper: "up", Work: "wk"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plain.OpenBlocks("d/y"); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("a tree with no block files: %v, want ErrUnsupported", err)
	}
}
