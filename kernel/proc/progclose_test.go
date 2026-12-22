package proc

// progclose_test.go - execve's program file is closed once opened
// (BUG-0192): ext2's Close lets its hold on the inode go, and a program run
// and then removed kept a nameless inode e2fsck rejected.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0192).

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

type closeCount struct {
	fs.FS
	opened, closed *int
}

type countedFile struct {
	fs.File
	closed *int
}

func (c closeCount) Open(name string) (fs.File, error) {
	f, err := c.FS.Open(name)
	if err != nil {
		return nil, err
	}
	*c.opened++
	return &countedFile{f, c.closed}, nil
}

func (f *countedFile) Close() error { *f.closed++; return f.File.Close() }

func (f *countedFile) ReadAt(b []byte, off int64) (int, error) {
	return f.File.(interface {
		ReadAt([]byte, int64) (int, error)
	}).ReadAt(b, off)
}

func TestProgramFileIsClosedBUG0192(t *testing.T) {
	var opened, closed int
	files := closeCount{fstest.MapFS{"bin/x": {Data: []byte("#!/bin/sh\nexit 0\n")}}, &opened, &closed}
	r, head, _, err := (&System{}).openProgram(files, "bin/x")
	if err != nil {
		t.Fatal(err)
	}
	if opened != 1 || closed != 1 {
		t.Errorf("opened %d, closed %d: want the program file closed once", opened, closed)
	}
	if string(head[:2]) != "#!" {
		t.Errorf("head %q", head)
	}
	b := make([]byte, 4)
	if n, err := r.ReadAt(b, 10); n != 4 || string(b) != "exit" {
		t.Errorf("ReadAt after Close: %q, %v", b[:n], err)
	}
}
