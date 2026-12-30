package proc_test

// bug0325_test.go - BUG-0325 to BUG-0327 (W58-S08), the sandboxes and the
// namespaces. unveil: the nearest path decides, a file not there yet can
// be made. A confined process mounts nothing. The mounts a user namespace
// came with keep their flags and stay, and its mounts do not spread out.
// reboot in a pid namespace ends that alone. And sigqueue's two calls.

import (
	"syscall"
	"testing"
)

func TestBUG0325UnveilNearestPath(t *testing.T) {
	r, p := permRig(t)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/d"), 0o777)
	r.create(p, "/tmp/d/secret", 0o644)
	unveil := func(path, perms string) {
		if e := r.call(p, nrUnveil, r.str(p, scratch, path), r.str(p, scratch+256, perms)); e != 0 {
			t.Fatalf("unveil %s %q = %d", path, perms, e)
		}
	}
	unveil("/tmp/d", "r")
	unveil("/tmp/d/secret", "")
	unveil("/tmp/d/new", "rwc")
	open := func(path string) int64 { return r.call(p, nrOpen, r.str(p, scratch, path), 0) }
	if fd := open("/tmp/d"); fd < 0 {
		t.Errorf("the unveiled directory = %d", fd)
	}
	if fd := open("/tmp/d/secret"); fd != -int64(syscall.EACCES) {
		t.Errorf("a file hidden in it = %d, want EACCES", fd)
	}
	if fd := r.create(p, "/tmp/d/new", 0o644); fd < 0 {
		t.Errorf("making a file unveiled before it was there = %d", fd)
	}
	if fd := r.create(p, "/tmp/d/other", 0o644); fd != -int64(syscall.EACCES) {
		t.Errorf("making another = %d, want EACCES", fd)
	}
	if e := r.call(p, nrUnlink, r.str(p, scratch, "/tmp/d/new")); e != 0 {
		t.Errorf("removing the file unveiled with c = %d", e)
	}
}

func TestBUG0326ConfinedProcessMountsNothing(t *testing.T) {
	r, p := mountRig(t)
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/m"), 0o755)
	if e := r.call(p, nrUnveil, r.str(p, scratch, "/tmp"), r.str(p, scratch+256, "rwc")); e != 0 {
		t.Fatalf("unveil = %d", e)
	}
	if e := r.mount(p, "/etc", "/tmp/m", "", msBind); e != -int64(syscall.EPERM) {
		t.Errorf("a bind of a hidden directory = %d, want EPERM", e)
	}
	if e := r.call(p, nrUmount2, r.str(p, scratch, "/tmp"), 0); e != -int64(syscall.EPERM) {
		t.Errorf("umount = %d, want EPERM", e)
	}
}

func TestBUG0326InheritedMountsAreLocked(t *testing.T) {
	r, root := usernsRig(t)
	r.call(root, nrMkdir, r.str(root, scratch, "/tmp/over"), 0o777)
	r.call(root, nrMkdir, r.str(root, scratch, "/tmp/b"), 0o777)
	if e := r.mount(root, "none", "/tmp/over", "tmpfs", msRdonly); e != 0 {
		t.Fatalf("mount = %d", e)
	}
	if e := r.mount(root, "", "/", "", msShared|msRec); e != 0 {
		t.Fatalf("make the tree shared = %d", e)
	}
	u := r.user(1000)
	r.mapSelf(u, 1000)
	if e := r.call(u, nrUnshare, 0x20000); e != 0 { // CLONE_NEWNS
		t.Fatalf("unshare = %d", e)
	}
	if e := r.mount(u, "", "/tmp/over", "", msRemount|msBind); e != -int64(syscall.EPERM) {
		t.Errorf("clearing an inherited MS_RDONLY = %d, want EPERM", e)
	}
	if e := r.call(u, nrUmount2, r.str(u, scratch, "/tmp/over"), mntDetach); e != -int64(syscall.EINVAL) {
		t.Errorf("umount of an inherited mount = %d, want EINVAL", e)
	}
	if e := r.mount(u, "/tmp", "/tmp/b", "", msBind); e != -int64(syscall.EINVAL) {
		t.Errorf("a bind without the mount that hides a directory = %d, want EINVAL", e)
	}
	if e := r.mount(u, "/tmp", "/tmp/b", "", msBind|msRec); e != 0 {
		t.Errorf("a recursive bind = %d", e)
	}
	if e := r.mount(u, "none", "/tmp/b", "tmpfs", 0); e != 0 {
		t.Errorf("a mount of its own = %d", e)
	}
	r.create(u, "/tmp/b/inside", 0o644)
	if e := r.call(root, nrStat, r.str(root, scratch, "/tmp/b/inside"), scratch+256); e != -int64(syscall.ENOENT) {
		t.Errorf("its mount spread to the first namespace: stat = %d", e)
	}
	if e := r.call(u, nrUmount2, r.str(u, scratch, "/tmp/b"), 0); e != 0 {
		t.Errorf("umount of its own = %d", e)
	}
}

func TestSigqueue(t *testing.T) {
	r, root := permRig(t)
	u, v := r.user(1000), r.user(1001)
	info := func(code int32) uint64 {
		b := make([]byte, 128)
		le.PutUint32(b[8:], uint32(code))
		le.PutUint32(b[16:], uint32(u.PID))
		le.PutUint32(b[20:], 1000)
		le.PutUint64(b[24:], 0x1234567890)
		r.put(u, scratch, b)
		return scratch
	}
	const siQueue, siUser, rt = -1, 0, 40
	if e := r.call(u, 129, uint64(root.PID), rt, info(siUser)); e != -int64(syscall.EPERM) {
		t.Errorf("a false si_code to another process = %d, want EPERM", e)
	}
	if e := r.call(u, 129, uint64(v.PID), rt, info(siQueue)); e != -int64(syscall.EPERM) {
		t.Errorf("another user's process = %d, want EPERM", e)
	}
	set := make([]byte, 8)
	le.PutUint64(set, 1<<(rt-1))
	r.put(u, scratch+512, set)
	r.call(u, 14, 0, scratch+512, 0, 8)
	if e := r.call(u, 129, uint64(u.PID), rt, info(siQueue)); e != 0 {
		t.Fatalf("rt_sigqueueinfo = %d", e)
	}
	if sig := r.call(u, 128, scratch+512, scratch+1024, 0, 8); sig != rt {
		t.Fatalf("rt_sigtimedwait = %d", sig)
	}
	if v := le.Uint64(read(u, scratch+1024+24, 8)); v != 0x1234567890 {
		t.Errorf("si_value = %#x", v)
	}
	if e := r.call(u, 297, uint64(u.PID), uint64(u.PID), rt, info(siQueue)); e != 0 {
		t.Errorf("rt_tgsigqueueinfo = %d", e)
	}
}
