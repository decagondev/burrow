package vfs

// syncat_test.go - fsync reaches the one file system its file is on
// (W57-S06), and all of them when that one cannot say.

import (
	"testing"

	"burrow/kernel/fs/memfs"
)

type syncCounter struct {
	*memfs.FS
	n int
}

func (s *syncCounter) Sync() error { s.n++; return nil }

func TestSyncAt(t *testing.T) {
	root, home := &syncCounter{FS: memfs.New()}, &syncCounter{FS: memfs.New()}
	v := New()
	for _, m := range []struct {
		at string
		f  *syncCounter
	}{{".", root}, {"home", home}} {
		if err := v.Mount(m.at, m.f, "ext4"); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.Mount("tmp", memfs.New(), "tmpfs"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		root, home int
	}{{"home/file", 0, 1}, {"etc/passwd", 1, 1}, {"homework", 2, 1}, {"tmp/x", 3, 2}} {
		if err := v.SyncAt(tc.name); err != nil {
			t.Fatal(err)
		}
		if root.n != tc.root || home.n != tc.home {
			t.Errorf("after %s: root %d, home %d, want %d and %d", tc.name, root.n, home.n, tc.root, tc.home)
		}
	}
}
