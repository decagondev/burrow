package memfs

// times_test.go - Chtimes (W29-S02, utimensat): both times set, a zero one
// kept, the root's too.

import (
	"io/fs"
	"testing"
	"time"

	"burrow/kernel/fsattr"
)

func TestChtimes(t *testing.T) {
	f := New()
	made := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	f.WriteFile("f", []byte("x"), 0o644, made)
	a, m := time.Unix(1_000_000_000, 0), time.Unix(1_000_000_005, 0)
	if err := f.Chtimes("f", a, m); err != nil {
		t.Fatal(err)
	}
	info, _ := fs.Stat(f, "f")
	attr, _ := fsattr.Of(info)
	if !info.ModTime().Equal(m) || !attr.Atime.Equal(a) {
		t.Errorf("times %v %v, want %v %v", attr.Atime, info.ModTime(), a, m)
	}
	if err := f.Chtimes("f", time.Time{}, made); err != nil {
		t.Fatal(err)
	}
	info, _ = fs.Stat(f, "f")
	attr, _ = fsattr.Of(info)
	if !info.ModTime().Equal(made) || !attr.Atime.Equal(a) {
		t.Errorf("a zero atime: times %v %v", attr.Atime, info.ModTime())
	}
	if err := f.Chtimes(".", a, m); err != nil {
		t.Errorf("the root: %v", err)
	}
	if err := f.Chtimes("none", a, m); err == nil {
		t.Error("no such file: no error")
	}
}

// BUG-0178: a file's access time is set when it is made and a write does
// not move it, so its data is newer than its last read (bash's test -N).
func TestWriteKeepsAtimeBUG0178(t *testing.T) {
	f := New()
	made, later := time.Unix(1_000_000_000, 0), time.Unix(1_000_000_001, 0)
	f.WriteFile("f", nil, 0o644, made)
	f.WriteFile("f", []byte("hello"), 0o644, later)
	info, _ := fs.Stat(f, "f")
	attr, _ := fsattr.Of(info)
	if !attr.Atime.Equal(made) || !info.ModTime().Equal(later) {
		t.Errorf("atime %v mtime %v, want %v %v", attr.Atime, info.ModTime(), made, later)
	}
}

// BUG-0194: UTIME_NOW is the change time's instant, so all three times are
// equal, as Linux's are after touch (find -newerca file file is false).
func TestChtimesNowIsTheChangeTimeBUG0194(t *testing.T) {
	f := New()
	f.WriteFile("f", []byte("x"), 0o644, time.Unix(1_000_000_000, 0))
	if err := f.Chtimes("f", fsattr.Now, fsattr.Now); err != nil {
		t.Fatal(err)
	}
	info, _ := fs.Stat(f, "f")
	attr, _ := fsattr.Of(info)
	if !attr.Atime.Equal(attr.Ctime) || !info.ModTime().Equal(attr.Ctime) {
		t.Errorf("atime %v mtime %v ctime %v, want one instant", attr.Atime, info.ModTime(), attr.Ctime)
	}
}
