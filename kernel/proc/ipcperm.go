package proc

// ipcperm.go - System V IPC's owners and permissions (W52-S02), shared by
// the segments (sysv.go) and the semaphore sets (sem.go, semctl.go): each
// object keeps its creator's and owner's ids as the kernel knows them and
// its mode. IPC_STAT reports the ids as the caller's user namespace names
// them (65534 for one it cannot name); IPC_SET changes the owner and the
// mode, and IPC_SET and IPC_RMID are for the creator, the owner or
// CAP_SYS_ADMIN in the IPC namespace's owner; every other use checks the
// mode against the caller as Linux's ipcperms does (owner, then group,
// then others; CAP_IPC_OWNER passes). Before W52 the ids read 0 and
// nothing was checked, so Xorg's MIT-SHM check could not tell a client in
// a container from root (PIT-214). Never lets an IPC_SET name an id the
// caller's namespace does not map.
// Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S02).

import (
	"encoding/binary"
	"syscall"
)

const capIPCOwner = 15 // CAP_IPC_OWNER

// ipcPerm is struct kern_ipc_perm's ids and mode.
type ipcPerm struct {
	uid, gid, cuid, cgid uint32 // the kernel's ids
	mode                 uint32 // the low nine bits
}

// newIPCPerm is the permission of an object c makes with flags' mode bits.
func newIPCPerm(c *Cred, flags uint64) ipcPerm {
	u, g := c.UID[idEff], c.GID[idEff]
	return ipcPerm{uid: u, gid: g, cuid: u, cgid: g, mode: uint32(flags & 0o777)}
}

// allows is ipcperms: whether c may use the object as flag asks (its
// low nine bits, as shmget's and semget's flags carry them, or 0o444 to
// read and 0o222 to alter). owner is the IPC namespace's user namespace.
func (ip *ipcPerm) allows(c *Cred, flag uint32, owner *userNS) bool {
	requested := (flag>>6 | flag>>3 | flag) & 0o7
	granted := ip.mode
	switch uid := c.UID[idEff]; {
	case uid == ip.cuid || uid == ip.uid:
		granted >>= 6
	case c.inGroupEff(ip.cgid) || c.inGroupEff(ip.gid):
		granted >>= 3
	}
	return requested&^granted&0o7 == 0 || c.nsCapable(owner, capIPCOwner)
}

// inGroupEff says whether gid is c's effective group or a supplementary one.
func (c *Cred) inGroupEff(gid uint32) bool {
	if gid == c.GID[idEff] {
		return true
	}
	for _, g := range c.Groups {
		if g == gid {
			return true
		}
	}
	return false
}

// mayChange says whether c may IPC_SET or IPC_RMID the object.
func (ip *ipcPerm) mayChange(c *Cred, owner *userNS) bool {
	uid := c.UID[idEff]
	return uid == ip.cuid || uid == ip.uid || c.nsCapable(owner, capSysAdmin)
}

// put writes the ids and mode into an ipc64_perm at b (key at 0, uid 4,
// gid 8, cuid 12, cgid 16, mode 20) as c's user namespace names them.
func (ip *ipcPerm) put(b []byte, c *Cred) {
	le, ns := binary.LittleEndian, c.userNS()
	le.PutUint32(b[4:], ns.fromKernel(ip.uid, false))
	le.PutUint32(b[8:], ns.fromKernel(ip.gid, true))
	le.PutUint32(b[12:], ns.fromKernel(ip.cuid, false))
	le.PutUint32(b[16:], ns.fromKernel(ip.cgid, true))
	le.PutUint16(b[20:], uint16(ip.mode))
}

// set is IPC_SET's change from the ipc64_perm at b (uid, gid and mode, as
// c's namespace names them); EINVAL for an id it does not map.
func (ip *ipcPerm) set(b []byte, c *Cred) error {
	le, ns := binary.LittleEndian, c.userNS()
	uid, okU := ns.toKernel(le.Uint32(b[4:]), false)
	gid, okG := ns.toKernel(le.Uint32(b[8:]), true)
	if !okU || !okG {
		return syscall.EINVAL
	}
	ip.uid, ip.gid, ip.mode = uid, gid, uint32(le.Uint16(b[20:]))&0o777
	return nil
}
