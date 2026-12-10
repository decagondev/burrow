package ext2_test

// times_test.go - Chtimes (W29-S02, utimensat): the inode's times to the
// second, a zero one kept, and e2fsck content with the volume.

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"burrow/kernel/fsattr"
	"burrow/kernel/vfs"
)

func TestChtimes(t *testing.T) {
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "f"), []byte("x"), 0o644)
	img := image(t, src, "-b", "1024")
	e, done := mountRW(t, img)
	a, m := time.Unix(1_000_000_000, 0), time.Unix(1_000_000_005, 0)
	if err := e.Chtimes("f", a, m); err != nil {
		t.Fatal(err)
	}
	if err := e.Chtimes("f", time.Time{}, when); err != nil {
		t.Fatal(err)
	}
	info, _ := fs.Stat(e, "f")
	attr, _ := vfs.AttrOf(info)
	if !info.ModTime().Equal(when) || !attr.Atime.Equal(a) {
		t.Errorf("times %v %v, want %v %v", attr.Atime, info.ModTime(), a, when)
	}
	done()
	fsck(t, img, "times")
}

// BUG-0194: UTIME_NOW is the change time's instant, so all three times are
// equal, as Linux's are after touch (find -newerca file file is false).
func TestChtimesNowIsTheChangeTimeBUG0194(t *testing.T) {
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "f"), []byte("x"), 0o644)
	img := image(t, src, "-b", "1024", "-I", "256")
	e, done := mountRW(t, img)
	defer done()
	if err := e.Chtimes("f", fsattr.Now, fsattr.Now); err != nil {
		t.Fatal(err)
	}
	info, _ := fs.Stat(e, "f")
	attr, _ := vfs.AttrOf(info)
	if !attr.Atime.Equal(attr.Ctime) || !info.ModTime().Equal(attr.Ctime) {
		t.Errorf("atime %v mtime %v ctime %v, want one instant", attr.Atime, info.ModTime(), attr.Ctime)
	}
}
