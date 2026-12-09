package ext2_test

// readhold_test.go - BUG-0191: a file opened for reading and then removed
// keeps its inode and blocks until it is closed, as on Linux; the next
// file made never takes them, and the reader still reads its own bytes.

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"testing"

	"burrow/kernel/fsattr"
)

func TestRemovedFileOpenForReadingLivesBUG0191(t *testing.T) {
	img := blank(t)
	e, done := mountRW(t, img)
	old := bytes.Repeat([]byte("old "), 1024)
	if err := e.WriteFile("f", old, 0o644, when); err != nil {
		t.Fatal(err)
	}
	r, err := e.Open("f")
	if err != nil {
		t.Fatal(err)
	}
	info, _ := r.Stat()
	ino := inoOf(info)
	if err := e.Remove("f"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ { // new files: none may take f's inode
		name := fmt.Sprintf("n%d", i)
		if err := e.WriteFile(name, bytes.Repeat([]byte("new "), 1024), 0o644, when); err != nil {
			t.Fatal(err)
		}
		ni, _ := fs.Stat(e, name)
		if inoOf(ni) == ino {
			t.Errorf("%s took the open file's inode %d", name, ino)
		}
	}
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, old) {
		t.Errorf("the removed file reads %d bytes (%v), want its own %d", len(got), err, len(old))
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	done()
	fsck(t, img, "after the last close of a removed file")
}

func inoOf(info fs.FileInfo) uint64 {
	a, _ := fsattr.Of(info)
	return a.Ino
}
