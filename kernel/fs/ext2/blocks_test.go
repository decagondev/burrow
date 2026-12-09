package ext2_test

// blocks_test.go - BUG-0190: stat's st_blocks is the inode's i_blocks, the
// 512-byte sectors it holds (indirect blocks too), not its size rounded up:
// a sparse file holds less than its size (coreutils' cp, dd and du tests).

import (
	"io/fs"
	"testing"

	"burrow/kernel/fsattr"
)

func TestBlocksAreTheInodesBUG0190(t *testing.T) {
	img := blank(t)
	e, done := mountRW(t, img)
	defer done()
	if err := e.WriteFile("small", []byte("seven b"), 0o644, when); err != nil {
		t.Fatal(err)
	}
	info, err := fs.Stat(e, "small")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := info.Sys().(fsattr.Attr)
	if !a.HasBlocks || a.Blocks == 0 || a.Blocks%2 != 0 {
		t.Errorf("a 7-byte file: Blocks %d (HasBlocks %v), want one whole block's sectors", a.Blocks, a.HasBlocks)
	}
	bf, err := e.OpenBlocks("small")
	if err != nil {
		t.Fatal(err)
	}
	if err := bf.Truncate(64 << 20); err != nil {
		t.Fatal(err)
	}
	info, _ = fs.Stat(e, "small")
	if b := info.Sys().(fsattr.Attr).Blocks; b != a.Blocks {
		t.Errorf("grown to 64 MiB by truncate: Blocks %d, want %d (a hole holds nothing)", b, a.Blocks)
	}
}
