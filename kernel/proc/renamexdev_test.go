// renamexdev_test.go - BUG-0090: rename and link across two mounts are
// EXDEV before any permission check, as on Linux.
package proc_test

import (
	"io/fs"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/fs/memfs"
)

func TestRenameAcrossMountsBug0090(t *testing.T) {
	r, v := vfsRig(t)
	other := memfs.New()
	other.MkdirAll("keys", 0o755, time.Time{})
	other.WriteFile("keys/a", []byte("x"), 0o644, time.Time{})
	other.Chmod(".", fs.ModeDir|0o555) // no one but root may write there
	other.Chmod("keys", fs.ModeDir|0o555)
	v.Mount("mnt", other, "memfs")
	root := r.spawn()
	r.call(root, nrChmod, r.str(root, scratch, "/tmp"), 0o1777)
	u := r.user(1000)
	r.call(u, 83, r.str(u, scratch, "/tmp/dir"), 0o755) // mkdir
	r.create(u, "/tmp/f", 0o644)
	r.put(u, scratch+600, append([]byte("/mnt/keys"), 0))
	if e := r.call(u, 82, r.str(u, scratch, "/tmp/dir"), scratch+600); e != -int64(syscall.EXDEV) {
		t.Errorf("rename /tmp/dir onto /mnt/keys = %d, want EXDEV (not EACCES)", e)
	}
	r.put(u, scratch+600, append([]byte("/mnt/f"), 0))
	if e := r.call(u, 86, r.str(u, scratch, "/tmp/f"), scratch+600); e != -int64(syscall.EXDEV) { // link
		t.Errorf("link /tmp/f to /mnt/f = %d, want EXDEV", e)
	}
	if e := r.call(u, 86, r.str(u, scratch, "/tmp/none"), scratch+600); e != -int64(syscall.ENOENT) {
		t.Errorf("link of nothing across mounts = %d, want ENOENT (the old name is looked up first)", e)
	}
}
