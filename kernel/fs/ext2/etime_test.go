package ext2_test

// etime_test.go - BUG-0157: an inode's times keep their nanoseconds in the
// extra fields of a 256-byte inode, across an unmount, as Linux keeps them;
// a 128-byte inode keeps whole seconds; e2fsck stays content.

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"burrow/kernel/vfs"
)

func TestBUG0157TimesKeepNanoseconds(t *testing.T) {
	for _, c := range []struct {
		inode string
		ns    int
	}{{"256", 123456789}, {"128", 0}} {
		src := t.TempDir()
		os.WriteFile(filepath.Join(src, "f"), []byte("x"), 0o644)
		img := image(t, src, "-b", "1024", "-I", c.inode)
		e, done := mountRW(t, img)
		a, m := time.Unix(1_000_000_000, 987654321), time.Unix(1_000_000_005, 123456789)
		if err := e.Chtimes("f", a, m); err != nil {
			t.Fatal(err)
		}
		done()
		e, done = mountRW(t, img) // from the disk, not what was cached
		info, err := fs.Stat(e, "f")
		if err != nil {
			t.Fatal(err)
		}
		attr, _ := vfs.AttrOf(info)
		if info.ModTime().Nanosecond() != c.ns || info.ModTime().Unix() != m.Unix() {
			t.Errorf("%s-byte inodes: mtime %v, want %d s and %d ns", c.inode, info.ModTime(), m.Unix(), c.ns)
		}
		if want := map[string]int{"256": 987654321, "128": 0}[c.inode]; attr.Atime.Nanosecond() != want {
			t.Errorf("%s-byte inodes: atime %v, want %d ns", c.inode, attr.Atime, want)
		}
		done()
		fsck(t, img, "nanoseconds on "+c.inode+"-byte inodes")
	}
}
