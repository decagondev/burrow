package proc

// userns.go - user namespaces (W41-S08): a Cred's user namespace, as
// Linux's cred->user_ns, with the maps from its ids to the kernel's.
// Every id the kernel keeps (credentials, file owners, socket peers) is
// the kernel's own, Linux's kuid; a namespace's ids appear only at the
// crossings: the id calls (credcalls.go), stat, chown, socket peers,
// signals' si_uid. A capability is held in a namespace (nsCapable, Linux's
// cap_capable): in the cred's own namespace through its sets, in a
// descendant by owning it (being its maker's euid in its parent) or by
// holding it in an ancestor; capable() asks for the initial namespace, so
// every check that does not name one stays root's. A namespace is made by
// anyone (unshare, clone, clone3 with CLONE_NEWUSER), whose ids must map in
// the current one, and its maker holds every capability in it; its maps
// are written once through /proc/<pid>/uid_map and gid_map (idmap.go).
// Never translates an id twice: kernel ids go in, a namespace's come out.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S08), POSIX_COVERAGE.md.

import (
	"io/fs"
	"sync"
	"sync/atomic"
	"syscall"

	"burrow/kernel/vfs"
)

const (
	overflowID   = 65534 // what an unmapped id reads as (/proc/sys/kernel/overflowuid)
	maxUserLevel = 32    // Linux's nesting limit
	maxExtents   = 340   // Linux's limit on a map's lines
)

// idExtent is one line of a map: count ids from first in the namespace
// are the kernel's ids from lower.
type idExtent struct{ first, lower, count uint32 }

// userNS is a user namespace. The initial one maps every id to itself.
type userNS struct {
	id           uint64
	parent       *userNS // nil for the initial one
	level        int     // 0 for the initial one
	owner, group uint32  // the kernel's ids of its maker's euid and egid

	mu            sync.Mutex
	uids, gids    []idExtent // written once (idmap.go)
	uidSet        bool
	gidSet        bool
	denySetgroups bool // /proc/<pid>/setgroups "deny", inherited by its children
}

// initUserNS is the initial user namespace.
var initUserNS = &userNS{id: 4026531837}

// maxUserNS is /proc/sys/user/max_user_namespaces: 0 refuses new ones.
var maxUserNS atomic.Int64

func init() { maxUserNS.Store(63414) }

// userNS is c's user namespace.
func (c *Cred) userNS() *userNS {
	if c.User != nil {
		return c.User
	}
	return initUserNS
}

// extents is ns's map of user (group false) or group ids.
func (ns *userNS) extents(group bool) []idExtent {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	if group {
		return ns.gids
	}
	return ns.uids
}

// toKernel is the kernel's id for id in ns; false when id is unmapped.
func (ns *userNS) toKernel(id uint32, group bool) (uint32, bool) {
	if ns == nil || ns == initUserNS {
		return id, id != keep
	}
	for _, e := range ns.extents(group) {
		if id >= e.first && id-e.first < e.count {
			return e.lower + (id - e.first), true
		}
	}
	return 0, false
}

// fromKernel is the kernel's id k as ns names it: overflowID when unmapped.
func (ns *userNS) fromKernel(k uint32, group bool) uint32 {
	if id, ok := ns.lookUp(k, group); ok {
		return id
	}
	return overflowID
}

// lookUp is k as ns names it, false when unmapped.
func (ns *userNS) lookUp(k uint32, group bool) (uint32, bool) {
	if ns == nil || ns == initUserNS {
		return k, true
	}
	for _, e := range ns.extents(group) {
		if k >= e.lower && k-e.lower < e.count {
			return e.first + (k - e.lower), true
		}
	}
	return 0, false
}

// mapped says whether the kernel's id k has a name in ns.
func (ns *userNS) mapped(k uint32, group bool) bool {
	_, ok := ns.lookUp(k, group)
	return ok
}

// under says whether ns is o or below it.
func (ns *userNS) under(o *userNS) bool {
	for n := ns; n != nil; n = n.parent {
		if n == o {
			return true
		}
	}
	return o == initUserNS
}

// nsCapable is Linux's cap_capable: whether c holds cap in ns.
func (c *Cred) nsCapable(ns *userNS, cap int) bool {
	if ns == nil {
		ns = initUserNS
	}
	mine := c.userNS()
	for {
		switch {
		case ns == mine:
			return c.Caps.eff()&(1<<cap) != 0
		case ns.level <= mine.level:
			return false
		case ns.parent == mine && ns.owner == c.UID[idEff]:
			return true // its maker holds every capability in it
		}
		ns = ns.parent
	}
}

// capableOn is Linux's capable_wrt_inode_uidgid: cap in c's namespace,
// and the file's owner and group have names there.
func (c *Cred) capableOn(info fs.FileInfo, cap int) bool {
	if c.User == nil {
		return c.capable(cap)
	}
	a, _ := vfs.AttrOf(info)
	return c.nsCapable(c.User, cap) && c.User.mapped(a.UID, false) && c.User.mapped(a.GID, true)
}

// isRoot says whether the kernel's uid k is root in c's namespace (its
// uid 0, if mapped), as commoncap.c's root_uid.
func (c *Cred) isRoot(k uint32) bool {
	r, ok := c.userNS().toKernel(0, false)
	return ok && k == r
}

// newUserNS makes a namespace below c's for c's maker: c's effective ids
// must have names in the current one, which must not be too deep, and the
// caller must not be chrooted.
func newUserNS(c *Cred, chrooted bool) (*userNS, error) {
	cur := c.userNS()
	switch {
	case chrooted:
		return nil, syscall.EPERM
	case cur.level+1 > maxUserLevel, maxUserNS.Load() <= 0:
		return nil, syscall.ENOSPC
	case !cur.mapped(c.UID[idEff], false) || !cur.mapped(c.GID[idEff], true):
		return nil, syscall.EPERM
	}
	cur.mu.Lock()
	deny := cur.denySetgroups
	cur.mu.Unlock()
	return &userNS{id: lastNS.Add(1), parent: cur, level: cur.level + 1, owner: c.UID[idEff],
		group: c.GID[idEff], denySetgroups: deny}, nil
}

// enterUserNS moves c into ns with every capability there, as Linux's
// set_cred_user_ns: permitted, effective and bounding full, inheritable
// and ambient empty, securebits cleared.
func (c *Cred) enterUserNS(ns *userNS) {
	c.User = ns
	c.Caps = caps{}
	c.Secure = 0
}

// mayUseSetgroups is userns_may_setgroups: the gid map written and
// setgroups not denied.
func (ns *userNS) mayUseSetgroups() bool {
	if ns == nil || ns == initUserNS {
		return true
	}
	ns.mu.Lock()
	defer ns.mu.Unlock()
	return ns.gidSet && !ns.denySetgroups
}

// owner is the user namespace that owns a part (nil: the initial one's).
func ownerOf(ns *userNS) *userNS {
	if ns == nil {
		return initUserNS
	}
	return ns
}

// MaxUserNamespaces is /proc/sys/user/max_user_namespaces (procfs).
func (s *System) MaxUserNamespaces() int64 { return maxUserNS.Load() }

// SetMaxUserNamespaces is a write of it (root's: the file is 0644).
func (s *System) SetMaxUserNamespaces(n int64) { maxUserNS.Store(n) }

// MountOwner is who owns the root of a file system p mounts (W41-S09: a
// tmpfs, as Linux's shmem_fill_super gives it the mounter's fs ids), and
// ids named in p's user namespace turned into the kernel's (tmpfs's uid=
// and gid= options; false for one with no name there).
func (p *Process) MountOwner() (uid, gid uint32) {
	c := p.Cred()
	return c.UID[idFS], c.GID[idFS]
}

// KernelID is id, named in p's user namespace, as the kernel keeps it.
func (p *Process) KernelID(id uint32, group bool) (uint32, bool) {
	c := p.Cred()
	return c.userNS().toKernel(id, group)
}
