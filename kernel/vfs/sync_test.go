package vfs

// sync_test.go - VFS.Sync asks every mounted Syncer, once each, and
// passes on the first error (R-11).

import (
	"errors"
	"testing"
	"testing/fstest"
)

type syncFS struct {
	fstest.MapFS
	calls int
	err   error
}

func (s *syncFS) Sync() error { s.calls++; return s.err }

func TestSyncAsksEveryMount(t *testing.T) {
	v := New()
	root, home := &syncFS{MapFS: fstest.MapFS{"home": {Mode: 0o755 | 1<<31}}}, &syncFS{MapFS: fstest.MapFS{}}
	bad := errors.New("disk gone")
	home.err = bad
	if err := v.Mount(".", root, "ext2"); err != nil {
		t.Fatal(err)
	}
	if err := v.Mount("home", home, "ext2"); err != nil {
		t.Fatal(err)
	}
	if err := v.Mount("tmp", fstest.MapFS{}, "ramfs"); err != nil {
		t.Fatal(err)
	}
	if err := v.Sync(); !errors.Is(err, bad) {
		t.Errorf("Sync = %v, want %v", err, bad)
	}
	if root.calls != 1 || home.calls != 1 {
		t.Errorf("calls: root %d, home %d; want 1 each", root.calls, home.calls)
	}
}
