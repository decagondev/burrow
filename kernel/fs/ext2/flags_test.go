package ext2_test

// flags_test.go - append-only and immutable inodes (W37-S04): every write
// path refuses what the flag forbids, for root as for anyone; an
// append-only file grows, a write-back that rewrites its last page with
// the same bytes is taken, a change is not; clearing the flag lifts it;
// e2fsck is clean after and sees the flag (debugfs stat).

import (
	"errors"
	"io"
	"strings"
	"syscall"
	"testing"
)

const (
	appendFL    = 0x20
	immutableFL = 0x10
)

func TestAppendOnlyAndImmutable(t *testing.T) {
	tool(t, "mke2fs")
	img := blank(t)
	e, done := mountRW(t, img)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	refused := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, syscall.EPERM) {
			t.Errorf("%s: %v, want EPERM", what, err)
		}
	}
	must(e.Mkdir("d", 0o755, when))
	b := open(t, e, "d/log")
	must(e.SetFlags("d/log", appendFL))
	if fl, err := e.Flags("d/log"); err != nil || fl&appendFL == 0 {
		t.Fatalf("Flags = %#x, %v", fl, err)
	}
	if _, err := b.WriteAt([]byte(" more"), 5); err != nil {
		t.Fatalf("an append: %v", err)
	}
	if _, err := b.WriteAt([]byte("start more and"), 0); err != nil {
		t.Fatalf("a write-back of the same bytes and more: %v", err)
	}
	_, err := b.WriteAt([]byte("X"), 2)
	refused("an overwrite", err)
	refused("a truncate", b.Truncate(3))
	refused("a whole new content", e.WriteFile("d/log", []byte("new"), 0o644, when))
	refused("remove", e.Remove("d/log"))
	refused("rename", e.Rename("d/log", "d/other"))
	refused("link", e.Link("d/log", "d/second"))
	refused("chmod", e.Chmod("d/log", 0o600))
	refused("chown", e.Chown("d/log", 5, 5))
	refused("utimes", e.Chtimes("d/log", when, when))
	must(e.WriteFile("d/x", []byte("x"), 0o644, when))
	refused("rename onto it", e.Rename("d/x", "d/log"))
	if got := string(readAll(t, b)); got != "start more and" {
		t.Fatalf("contents %q", got)
	}

	must(e.SetFlags("d", appendFL))
	must(e.WriteFile("d/new", []byte("n"), 0o644, when)) // an append-only directory takes new names
	refused("remove from an append-only directory", e.Remove("d/x"))
	must(e.SetFlags("d", immutableFL))
	refused("create in an immutable directory", e.WriteFile("d/newer", []byte("n"), 0o644, when))
	refused("mkdir in an immutable directory", e.Mkdir("d/sub", 0o755, when))
	must(e.SetFlags("d", 0))

	must(e.SetFlags("d/x", immutableFL))
	bx, err := e.OpenBlocks("d/x")
	must(err)
	_, err = bx.WriteAt([]byte("y"), 1)
	refused("an append to an immutable file", err)
	refused("remove an immutable file", e.Remove("d/x"))

	must(e.SetFlags("d/log", 0))
	must(e.SetFlags("d/x", 0))
	must(b.Truncate(0))
	must(e.Rename("d/log", "d/old"))
	must(bx.(io.Closer).Close()) // or it lives on, removed, until it is (orphan.go)
	must(e.Remove("d/x"))
	must(e.SetFlags("d/old", appendFL))
	must(e.Sync())
	done()
	fsck(t, img, "after the flags")
	if out := run(t, tool(t, "debugfs"), "-R", "stat /d/old", img); !strings.Contains(out, "Flags: 0x20") {
		t.Fatalf("debugfs stat: %s", out)
	}
}
