package main

// rootfs_test.go - resolveIn keeps links inside the root, tmpcopyup's
// snapshot comes back whole, lookPath searches the process's PATH (W41-S05).

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveInStaysInside(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "usr/lib"), 0o755)
	os.Symlink("/usr/lib", filepath.Join(root, "lib"))
	os.Symlink("../../../../etc", filepath.Join(root, "usr/up"))
	os.Symlink("loop", filepath.Join(root, "loop"))
	for in, want := range map[string]string{
		"/lib/x":       "usr/lib/x",
		"/usr/up/pw":   "etc/pw",
		"/../../etc":   "etc",
		"/new/dir":     "new/dir",
		"/lib/../bin":  "usr/bin",
		"/./usr//lib/": "usr/lib",
	} {
		got, err := resolveIn(root, in)
		if err != nil || got != filepath.Join(root, want) {
			t.Errorf("%s: %s %v, want %s", in, got, err, want)
		}
	}
	if _, err := resolveIn(root, "/loop/x"); err == nil {
		t.Error("a link loop resolved")
	}
}

func TestCopyUpRoundTrip(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(src, "a/b"), 0o750)
	os.WriteFile(filepath.Join(src, "a/b/f"), []byte("hello"), 0o640)
	os.Symlink("a/b/f", filepath.Join(src, "l"))
	if err := restore(dst, snapshot(src)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "a/b/f")); string(b) != "hello" {
		t.Errorf("file %q", b)
	}
	if l, _ := os.Readlink(filepath.Join(dst, "l")); l != "a/b/f" {
		t.Errorf("link %q", l)
	}
	if st, _ := os.Stat(filepath.Join(dst, "a/b")); st == nil || st.Mode().Perm() != 0o750 {
		t.Errorf("dir mode %v", st)
	}
}

func TestLookPath(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "prog"), []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(d, "plain"), nil, 0o644)
	if p, err := lookPath("prog", []string{"PATH=/nope:" + d}); err != nil || p != filepath.Join(d, "prog") {
		t.Errorf("prog: %s %v", p, err)
	}
	if _, err := lookPath("plain", []string{"PATH=" + d}); err == nil {
		t.Error("a file without x found")
	}
	if p, _ := lookPath("/bin/x", nil); p != "/bin/x" {
		t.Error("a path was searched")
	}
}
