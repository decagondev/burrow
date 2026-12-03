package ext2_test

// zerotail_test.go - W41-S10, BUG-0145: a slow symlink's block (and a whole-file
// write's last block) holds zeros after the data, never the bytes a freed
// block held before; e2fsck refuses a slow link whose block string is not
// exactly its size (podman's overlay/l links on a reused block, W41-S10).

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"burrow/kernel/fsattr"
)

func TestBug0145ReusedBlockTailIsZero(t *testing.T) {
	img := blank(t)
	e, done := mountRW(t, img)
	junk := bytes.Repeat([]byte{0xce}, 64<<10) // blocks full of non-zero bytes, then freed
	if err := e.WriteFile("junk", junk, 0o644, when); err != nil {
		t.Fatal(err)
	}
	if err := e.Remove("junk"); err != nil {
		t.Fatal(err)
	}
	target := "../" + strings.Repeat("5a9bfd996c6d", 5) + "/diff" // 72 bytes, as podman's overlay/l links
	for i := 0; i < 32; i++ {
		if err := e.Symlink(target, fmt.Sprintf("l%02d", i), fsattr.New{Mtime: when}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.WriteFile("short", []byte("seven b"), 0o644, when); err != nil {
		t.Fatal(err)
	}
	done()
	fsck(t, img, "after slow links on freed blocks")
}
