package proc_test

// jail_test.go - W39-S02: unshare's new UTS, IPC and mount parts, setns
// through a pidfd, pivot_root in a mount namespace of its own, and the
// refusals (a user, CLONE_NEWUSER, the kinds of later slices).

import (
	"strings"
	"syscall"
	"testing"
)

const (
	nrUnshare, nrSetns, nrPivotRoot, nrPidfdOpen = 272, 308, 155, 434
	nrSethostname, nrUname, nrShmget             = 170, 63, 29
	newNS, newUTS, newIPC                        = 0x20000, 0x04000000, 0x08000000
	newUser, newPID, newNet                      = 0x10000000, 0x20000000, 0x40000000
)

func TestUnshareUTSAndSetns(t *testing.T) {
	r, a := mountRig(t)
	b := r.spawn()
	if e := r.call(a, nrUnshare, newUTS); e != 0 {
		t.Fatalf("unshare(CLONE_NEWUTS) = %d", e)
	}
	r.str(a, scratch, "jail")
	if e := r.call(a, nrSethostname, scratch, 4); e != 0 {
		t.Fatalf("sethostname = %d", e)
	}
	r.call(a, nrUname, scratch+512)
	if got := strings.TrimRight(string(read(a, scratch+512+65, 6)), "\x00"); got != "jail" {
		t.Errorf("the new UTS part's name = %q", got)
	}
	r.call(b, nrUname, scratch+512)
	if got := strings.TrimRight(string(read(b, scratch+512+65, 6)), "\x00"); got != "burrow" {
		t.Errorf("outside the new part = %q", got)
	}
	fd := r.call(b, nrPidfdOpen, uint64(a.PID), 0)
	if fd < 0 {
		t.Fatalf("pidfd_open = %d", fd)
	}
	if e := r.call(b, nrSetns, uint64(fd), newUTS); e != 0 {
		t.Fatalf("setns(pidfd, CLONE_NEWUTS) = %d", e)
	}
	r.call(b, nrUname, scratch+512)
	if got := strings.TrimRight(string(read(b, scratch+512+65, 6)), "\x00"); got != "jail" {
		t.Errorf("after setns = %q", got)
	}
	if e := r.call(b, nrSetns, uint64(fd), 0); e != -int64(syscall.EINVAL) {
		t.Errorf("setns(pidfd, 0) = %d", e)
	}
}

func TestUnshareRefusals(t *testing.T) {
	r, p := mountRig(t)
	u := r.user(1000)
	if e := r.call(u, nrUnshare, newUTS); e != -int64(syscall.EPERM) {
		t.Errorf("a user's unshare = %d", e)
	}
	if e := r.call(p, nrUnshare, 0x80); e != -int64(syscall.EINVAL) { // CLONE_NEWTIME: not served
		t.Errorf("CLONE_NEWTIME = %d", e)
	}
	if e := r.call(p, nrUnshare, 0x400|0x200); e != 0 {
		t.Errorf("unshare(CLONE_FILES|CLONE_FS) = %d", e)
	}
	r.str(u, scratch, "x")
	if e := r.call(u, nrSethostname, scratch, 1); e != -int64(syscall.EPERM) {
		t.Errorf("a user's sethostname = %d", e)
	}
	if e := r.call(p, nrUnshare, newUser); e != 0 { // W41-S08: user namespaces (userns_test.go)
		t.Errorf("CLONE_NEWUSER = %d, want 0", e)
	}
}

func TestUnshareIPC(t *testing.T) {
	r, a := mountRig(t)
	b := r.spawn()
	if id := r.call(a, nrShmget, 0x1234, 4096, 0o1000|0o600); id < 0 { // IPC_CREAT
		t.Fatalf("shmget = %d", id)
	}
	if id := r.call(b, nrShmget, 0x1234, 4096, 0); id < 0 {
		t.Errorf("the key from another process = %d", id)
	}
	r.call(b, nrUnshare, newIPC)
	if id := r.call(b, nrShmget, 0x1234, 4096, 0); id != -int64(syscall.ENOENT) {
		t.Errorf("the key in a new IPC part = %d, want ENOENT", id)
	}
}

func TestMountNamespaceAndPivotRoot(t *testing.T) {
	r, a := mountRig(t)
	b := r.spawn()
	r.call(a, nrMkdir, r.str(a, scratch, "/tmp/new"), 0o755)
	if e := r.call(a, nrUnshare, newNS); e != 0 {
		t.Fatalf("unshare(CLONE_NEWNS) = %d", e)
	}
	if e := r.mount(a, "none", "/tmp/new", "tmpfs", 0); e != 0 {
		t.Fatalf("mount = %d", e)
	}
	r.create(a, "/tmp/new/hello", 0o644)
	if e := r.call(b, nrStat, r.str(b, scratch, "/tmp/new/hello"), scratch+256); e != -int64(syscall.ENOENT) {
		t.Errorf("another namespace sees the mount: %d", e)
	}
	r.call(a, nrMkdir, r.str(a, scratch, "/tmp/new/old"), 0o755)
	if e := r.call(a, nrPivotRoot, r.str(a, scratch, "/tmp/new"), r.str(a, scratch+256, "/tmp/new/old")); e != 0 {
		t.Fatalf("pivot_root = %d", e)
	}
	for name, want := range map[string]int64{"/hello": 0, "/old/etc/motd": 0, "/etc/motd": -int64(syscall.ENOENT)} {
		if e := r.call(a, nrStat, r.str(a, scratch, name), scratch+256); e != want {
			t.Errorf("stat %s after pivot_root = %d, want %d", name, e, want)
		}
	}
	if e := r.call(a, nrUmount2, r.str(a, scratch, "/old"), mntDetach); e != 0 {
		t.Fatalf("umount2 /old = %d", e)
	}
	if e := r.call(a, nrStat, r.str(a, scratch, "/old/etc/motd"), scratch+256); e != -int64(syscall.ENOENT) {
		t.Errorf("the old root after its unmount = %d", e)
	}
	if e := r.call(b, nrStat, r.str(b, scratch, "/etc/motd"), scratch+256); e != 0 {
		t.Errorf("the first namespace's root after another pivots = %d", e)
	}
}

func TestPivotRootDotDot(t *testing.T) { // crun's pivot_root(".", "."), then umount2(".", MNT_DETACH)
	r, a := mountRig(t)
	r.call(a, nrMkdir, r.str(a, scratch, "/tmp/new"), 0o755)
	r.call(a, nrUnshare, newNS)
	r.mount(a, "none", "/tmp/new", "tmpfs", 0)
	r.create(a, "/tmp/new/hello", 0o644)
	r.call(a, nrChdir, r.str(a, scratch, "/tmp/new"))
	if e := r.call(a, nrPivotRoot, r.str(a, scratch, "."), r.str(a, scratch+256, ".")); e != 0 {
		t.Fatalf("pivot_root(., .) = %d", e)
	}
	if e := r.call(a, nrUmount2, r.str(a, scratch, "."), mntDetach); e != 0 {
		t.Fatalf("umount2(., MNT_DETACH) = %d", e)
	}
	if e := r.call(a, nrStat, r.str(a, scratch, "/hello"), scratch+256); e != 0 {
		t.Errorf("/hello in the new root = %d", e)
	}
	if e := r.call(a, nrStat, r.str(a, scratch, "/etc/motd"), scratch+256); e != -int64(syscall.ENOENT) {
		t.Errorf("the old root is gone: %d", e)
	}
}
