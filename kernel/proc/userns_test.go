package proc_test

// userns_test.go - W41-S08: user namespaces over the real VFS and procfs:
// unshare by a user, its ids before and after the maps, the map rules
// (once, the owner mapping only itself, setgroups first for gids), ids
// at the crossings (stat, chown, setuid), capabilities held only in the
// namespace and its own parts, nesting, setns into one, the limit.
// user/usernstest checks the same on Linux and on Burrow.

import (
	"encoding/binary"
	"fmt"
	"io/fs"
	"syscall"
	"testing"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/proc"
	"burrow/kernel/procfs"
)

const nrWriteFD, nrStatFD = 1, 4

func usernsRig(t *testing.T) (*rig, *proc.Process) {
	r, v := vfsRig(t)
	v.Mount("proc", procfs.New(r.sys, procfs.Static{CPUs: 1}), "proc")
	r.sys.AddFSType("tmpfs", func(string, string, *proc.Process) (fs.FS, error) { return memfs.New(), nil })
	r.sys.AddFSType("disk", func(string, string, *proc.Process) (fs.FS, error) { return memfs.New(), nil })
	root := r.spawn()
	if e := r.call(root, nrChmod, r.str(root, scratch, "/tmp"), 0o1777); e != 0 {
		t.Fatalf("chmod /tmp = %d", e)
	}
	return r, root
}

// writeFile writes s to path as p: the open's error, else the write's answer.
func (r *rig) writeFile(p *proc.Process, path, s string) int64 {
	fd := r.call(p, nrOpen, r.str(p, scratch, path), oWRONLY|0o1000) // O_TRUNC, as a shell's >
	if fd < 0 {
		return fd
	}
	defer r.call(p, nrClose, uint64(fd))
	return r.call(p, nrWriteFD, uint64(fd), r.str(p, scratch+2048, s), uint64(len(s)))
}

// owner is path's st_uid and st_gid as p sees them.
func (r *rig) owner(p *proc.Process, path string) (uint32, uint32) {
	r.t.Helper()
	if e := r.call(p, nrStatFD, r.str(p, scratch, path), scratch+1024); e != 0 {
		r.t.Fatalf("stat %s = %d", path, e)
	}
	b := read(p, scratch+1024, 36)
	return binary.LittleEndian.Uint32(b[28:]), binary.LittleEndian.Uint32(b[32:])
}

// mapSelf unshares p's user namespace and maps root there to id.
func (r *rig) mapSelf(p *proc.Process, id int) {
	r.t.Helper()
	if e := r.call(p, nrUnshare, newUser); e != 0 {
		r.t.Fatalf("unshare(CLONE_NEWUSER) = %d", e)
	}
	dir := fmt.Sprintf("/proc/%d/", p.PID)
	for _, w := range [][2]string{{"uid_map", fmt.Sprintf("0 %d 1\n", id)}, {"setgroups", "deny"}, {"gid_map", fmt.Sprintf("0 %d 1\n", id)}} {
		if e := r.writeFile(p, dir+w[0], w[1]); e < 0 {
			r.t.Fatalf("write %s = %d", w[0], e)
		}
	}
}

func TestUserNSRootInsideUserOutside(t *testing.T) {
	r, root := usernsRig(t)
	u := r.user(1000)
	r.create(u, "/tmp/mine", 0o644)
	if e := r.call(u, nrUnshare, newUser); e != 0 {
		t.Fatalf("a user's unshare(CLONE_NEWUSER) = %d", e)
	}
	if id := r.call(u, nrGetuid); id != 65534 {
		t.Errorf("getuid before the map = %d, want 65534", id)
	}
	dir := fmt.Sprintf("/proc/%d/", u.PID)
	if e := r.writeFile(u, dir+"uid_map", "0 0 1\n"); e != -int64(syscall.EPERM) {
		t.Errorf("mapping the host's root = %d, want EPERM", e)
	}
	if e := r.writeFile(u, dir+"gid_map", "0 1000 1\n"); e != -int64(syscall.EPERM) {
		t.Errorf("gid_map before setgroups deny = %d, want EPERM", e)
	}
	if e := r.writeFile(u, dir+"uid_map", "0 1000 1\n"); e < 0 {
		t.Fatalf("uid_map = %d", e)
	}
	if e := r.writeFile(u, dir+"uid_map", "0 1000 1\n"); e != -int64(syscall.EPERM) {
		t.Errorf("a second uid_map = %d, want EPERM", e)
	}
	r.writeFile(u, dir+"setgroups", "deny")
	if e := r.writeFile(u, dir+"gid_map", "0 1000 1\n"); e < 0 {
		t.Fatalf("gid_map = %d", e)
	}
	if e := r.writeFile(u, dir+"setgroups", "allow"); e != -int64(syscall.EPERM) {
		t.Errorf("setgroups allow again = %d, want EPERM", e)
	}
	if id := r.call(u, nrGetuid); id != 0 {
		t.Errorf("getuid inside = %d, want 0", id)
	}
	if uid, gid := r.owner(u, "/tmp/mine"); uid != 0 || gid != 0 {
		t.Errorf("its own file inside = %d:%d, want 0:0", uid, gid)
	}
	if uid, _ := r.owner(u, "/etc/motd"); uid != 65534 {
		t.Errorf("root's file inside = %d, want 65534", uid)
	}
	if uid, _ := r.owner(root, "/tmp/mine"); uid != 1000 {
		t.Errorf("its file outside = %d, want 1000", uid)
	}
	r.create(u, "/tmp/made", 0o644)
	if uid, gid := r.owner(root, "/tmp/made"); uid != 1000 || gid != 1000 {
		t.Errorf("a file made inside, outside = %d:%d, want 1000:1000", uid, gid)
	}
	if e := r.call(u, nrChown, r.str(u, scratch, "/tmp/mine"), 5, 0); e != -int64(syscall.EINVAL) {
		t.Errorf("chown to an unmapped id = %d, want EINVAL", e)
	}
	if e := r.call(u, nrSetuid, 5); e != -int64(syscall.EINVAL) {
		t.Errorf("setuid to an unmapped id = %d, want EINVAL", e)
	}
	if e := r.call(u, nrSetgroups, 0, 0); e != -int64(syscall.EPERM) {
		t.Errorf("setgroups with setgroups denied = %d, want EPERM", e)
	}
}

func TestUserNSCapabilitiesStayInside(t *testing.T) {
	r, root := usernsRig(t)
	u := r.user(1000)
	r.mapSelf(u, 1000)
	r.call(root, nrMkdir, r.str(root, scratch, "/tmp/m"), 0o777)
	r.str(u, scratch+512, "box")
	if e := r.call(u, nrSethostname, scratch+512, 3); e != -int64(syscall.EPERM) {
		t.Errorf("sethostname of the host's UTS = %d, want EPERM", e)
	}
	if e := r.mount(u, "", "/tmp/m", "tmpfs", 0); e != -int64(syscall.EPERM) {
		t.Errorf("mount in the host's mount namespace = %d, want EPERM", e)
	}
	if e := r.writeFile(u, "/etc/motd", "x"); e != -int64(syscall.EACCES) {
		t.Errorf("writing root's file = %d, want EACCES", e)
	}
	if e := r.call(u, nrKill, uint64(root.PID), 0); e != -int64(syscall.EPERM) {
		t.Errorf("kill of a root process = %d, want EPERM", e)
	}
	if e := r.call(u, nrUnshare, newNS|newUTS); e != 0 {
		t.Fatalf("unshare of its own mount and UTS namespaces = %d", e)
	}
	if e := r.call(u, nrSethostname, scratch+512, 3); e != 0 {
		t.Errorf("sethostname of its own UTS = %d", e)
	}
	if e := r.mount(u, "", "/tmp/m", "tmpfs", 0); e != 0 {
		t.Errorf("tmpfs in its own mount namespace = %d", e)
	}
	if e := r.mount(u, "/dev/sda", "/tmp/m", "disk", 0); e != -int64(syscall.EPERM) {
		t.Errorf("a disk's file system = %d, want EPERM", e)
	}
}

func TestUserNSNestedAndLimit(t *testing.T) {
	r, root := usernsRig(t)
	u := r.user(1000)
	r.mapSelf(u, 1000)
	if e := r.call(u, nrUnshare, newUser); e != 0 {
		t.Fatalf("a nested user namespace = %d", e)
	}
	if e := r.writeFile(u, fmt.Sprintf("/proc/%d/uid_map", u.PID), "5 0 1\n"); e < 0 {
		t.Fatalf("the nested uid_map = %d", e)
	}
	if id := r.call(u, nrGetuid); id != 5 {
		t.Errorf("getuid two deep = %d, want 5", id)
	}
	if e := r.writeFile(root, "/proc/sys/user/max_user_namespaces", "0"); e < 0 {
		t.Fatalf("max_user_namespaces = %d", e)
	}
	v := r.user(1001)
	if e := r.call(v, nrUnshare, newUser); e != -int64(syscall.ENOSPC) {
		t.Errorf("unshare with the limit at 0 = %d, want ENOSPC", e)
	}
	if e := r.writeFile(v, "/proc/sys/user/max_user_namespaces", "9"); e != -int64(syscall.EACCES) {
		t.Errorf("a user setting the limit = %d, want EACCES", e)
	}
	r.writeFile(root, "/proc/sys/user/max_user_namespaces", "63414")
}

func TestUserNSSetns(t *testing.T) {
	r, root := usernsRig(t)
	u := r.user(1000)
	r.mapSelf(u, 1000)
	path := fmt.Sprintf("/proc/%d/ns/user", u.PID)
	other := r.user(2000)
	fd := r.call(other, nrOpen, r.str(other, scratch, path), 0)
	if fd >= 0 {
		if e := r.call(other, nrSetns, uint64(fd), newUser); e != -int64(syscall.EPERM) {
			t.Errorf("another user's setns = %d, want EPERM", e)
		}
	}
	fd = r.call(root, nrOpen, r.str(root, scratch, path), 0)
	if fd < 0 {
		t.Fatalf("open %s = %d", path, fd)
	}
	if e := r.call(root, nrSetns, uint64(fd), newUser); e != 0 {
		t.Fatalf("root's setns into it = %d", e)
	}
	if id := r.call(root, nrGetuid); id != 65534 { // the host's root has no name there
		t.Errorf("root's uid inside = %d, want 65534", id)
	}
	if e := r.call(root, nrSetns, uint64(fd), newUser); e != -int64(syscall.EINVAL) {
		t.Errorf("setns into its own user namespace = %d, want EINVAL", e)
	}
}
