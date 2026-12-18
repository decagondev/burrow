package proc_test

// sysvperm_test.go - W52-S02: System V IPC's owners and permissions
// (ipcperm.go): a segment and a semaphore set record their maker's ids and
// mode, another user is refused (EACCES to use, EPERM to change), the owner
// hands one over with IPC_SET, root passes, and IPC_STAT names the ids as
// the caller's user namespace does. Then user namespaces three deep, as
// podman's, keep-id's and bubblewrap's stack up (PIT-215), with the ids at
// each level.

import (
	"encoding/binary"
	"fmt"
	"syscall"
	"testing"

	"burrow/kernel/proc"
)

const (
	nrShmat, nrShmctl          = 30, 31 // shmget (jail_test.go) and the semaphores' (sem_test.go) are named already
	ipcCreat, ipcStat, ipcSet  = 0o1000, 2, 1
	ipcRmid, shmRdonly, getVal = 0, 0o10000, 12
)

// ipcIDs are the uid, gid, cuid and cgid an IPC_STAT shows p, and the mode.
func (r *rig) ipcIDs(p *proc.Process, nr, id uint64) (ids [4]uint32, mode uint16, e int64) {
	args := []uint64{id, ipcStat, scratch + 1024}
	if nr == nrSemctl {
		args = []uint64{id, 0, ipcStat, scratch + 1024}
	}
	if e = r.call(p, nr, args...); e != 0 {
		return ids, 0, e
	}
	b := read(p, scratch+1024, 24)
	for i := range ids {
		ids[i] = binary.LittleEndian.Uint32(b[4+4*i:])
	}
	return ids, binary.LittleEndian.Uint16(b[20:]), 0
}

func TestSysvSegmentOwners(t *testing.T) {
	r, root := usernsRig(t)
	u, v := r.user(1000), r.user(1001)
	id := uint64(r.call(u, nrShmget, 0, 4096, ipcCreat|0o600))
	if ids, mode, e := r.ipcIDs(u, nrShmctl, id); e != 0 || ids != [4]uint32{1000, 1000, 1000, 1000} || mode != 0o600 {
		t.Errorf("IPC_STAT by its maker = %v %o %d, want 1000s and 0600", ids, mode, e)
	}
	if at := r.call(v, nrShmat, id, 0, 0); at != -int64(syscall.EACCES) {
		t.Errorf("shmat by another user = %d, want EACCES", at)
	}
	if _, _, e := r.ipcIDs(v, nrShmctl, id); e != -int64(syscall.EACCES) {
		t.Errorf("IPC_STAT by another user = %d, want EACCES", e)
	}
	if e := r.call(v, nrShmctl, id, ipcRmid, 0); e != -int64(syscall.EPERM) {
		t.Errorf("IPC_RMID by another user = %d, want EPERM", e)
	}
	if at := r.call(root, nrShmat, id, 0, shmRdonly); at < 0 {
		t.Errorf("shmat by root = %d", at)
	}
	ds := make([]byte, 112)
	binary.LittleEndian.PutUint32(ds[4:], 1001)
	binary.LittleEndian.PutUint32(ds[8:], 1001)
	binary.LittleEndian.PutUint16(ds[20:], 0o640)
	r.put(u, scratch+2048, ds)
	if e := r.call(u, nrShmctl, id, ipcSet, scratch+2048); e != 0 {
		t.Fatalf("IPC_SET by its maker = %d", e)
	}
	if ids, mode, e := r.ipcIDs(v, nrShmctl, id); e != 0 || ids != [4]uint32{1001, 1001, 1000, 1000} || mode != 0o640 {
		t.Errorf("IPC_STAT by the new owner = %v %o %d", ids, mode, e)
	}
	if e := r.call(v, nrShmctl, id, ipcRmid, 0); e != 0 {
		t.Errorf("IPC_RMID by the new owner = %d", e)
	}
}

func TestSysvIDsInAUserNS(t *testing.T) {
	r, root := usernsRig(t)
	rootSeg := uint64(r.call(root, nrShmget, 0, 4096, ipcCreat|0o644))
	u := r.user(1000)
	mine := uint64(r.call(u, nrShmget, 0, 4096, ipcCreat|0o644))
	r.mapSelf(u, 1000) // root inside is 1000 outside
	if ids, _, e := r.ipcIDs(u, nrShmctl, mine); e != 0 || ids != [4]uint32{0, 0, 0, 0} {
		t.Errorf("its own segment inside = %v %d, want 0s", ids, e)
	}
	if ids, _, e := r.ipcIDs(u, nrShmctl, rootSeg); e != 0 || ids != [4]uint32{65534, 65534, 65534, 65534} {
		t.Errorf("root's segment inside = %v %d, want 65534s", ids, e)
	}
	sem := uint64(r.call(u, nrSemget, 0, 1, ipcCreat|0o600))
	if ids, mode, e := r.ipcIDs(root, nrSemctl, sem); e != 0 || ids != [4]uint32{1000, 1000, 1000, 1000} || mode != 0o600 {
		t.Errorf("the set it made, seen outside = %v %o %d", ids, mode, e)
	}
	w := r.user(1001)
	if e := r.call(w, nrSemctl, sem, 0, getVal); e != -int64(syscall.EACCES) {
		t.Errorf("GETVAL by another user = %d, want EACCES", e)
	}
	r.put(w, scratch+512, []byte{0, 0, 1, 0, 0, 0}) // {0, +1, 0}
	if e := r.call(w, nrSemop, sem, scratch+512, 1); e != -int64(syscall.EACCES) {
		t.Errorf("semop by another user = %d, want EACCES", e)
	}
}

func TestUserNSThreeDeep(t *testing.T) {
	r, root := usernsRig(t)
	r.create(root, "/tmp/rootfile", 0o644)
	u := r.user(1000)
	r.create(u, "/tmp/mine", 0o644)
	r.mapSelf(u, 1000)                              // podman's: root inside
	if e := r.call(u, nrUnshare, newUser); e != 0 { // keep-id's: 1000 inside is podman's root
		t.Fatalf("a second user namespace = %d", e)
	}
	dir := fmt.Sprintf("/proc/%d/", u.PID)
	for _, w := range [][2]string{{"uid_map", "1000 0 1\n"}, {"setgroups", "deny"}, {"gid_map", "1000 0 1\n"}} {
		if e := r.writeFile(u, dir+w[0], w[1]); e < 0 {
			t.Fatalf("keep-id's %s = %d", w[0], e)
		}
	}
	if id := r.call(u, nrGetuid); id != 1000 {
		t.Errorf("getuid two deep = %d, want 1000", id)
	}
	if e := r.call(u, nrUnshare, newUser); e != 0 { // bubblewrap's, by the unprivileged 1000
		t.Fatalf("a third user namespace = %d", e)
	}
	for _, w := range [][2]string{{"uid_map", "1000 1000 1\n"}, {"setgroups", "deny"}, {"gid_map", "1000 1000 1\n"}} {
		if e := r.writeFile(u, dir+w[0], w[1]); e < 0 {
			t.Fatalf("bubblewrap's %s = %d", w[0], e)
		}
	}
	if id := r.call(u, nrGetuid); id != 1000 {
		t.Errorf("getuid three deep = %d, want 1000", id)
	}
	if uid, gid := r.owner(u, "/tmp/mine"); uid != 1000 || gid != 1000 {
		t.Errorf("its own file three deep is %d:%d, want 1000:1000", uid, gid)
	}
	if uid, _ := r.owner(u, "/tmp/rootfile"); uid != 65534 {
		t.Errorf("root's file three deep is owned by %d, want 65534", uid)
	}
	if fd := r.create(u, "/tmp/made3", 0o644); fd < 0 {
		t.Fatalf("create three deep = %d", fd)
	}
	if uid, _ := r.owner(root, "/tmp/made3"); uid != 1000 {
		t.Errorf("a file made three deep is %d outside, want 1000", uid)
	}
}
