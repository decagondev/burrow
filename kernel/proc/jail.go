package proc

// jail.go - the jail (W39-S02, ADR-0017 to come): one value per process
// that holds what it shares with others, a part for each of Linux's
// namespaces Burrow serves: the mount table (a vfs view), the UTS names and
// the IPC objects (SysV segments and semaphores, /dev/shm). A part is
// shared until a process asks for a new one (unshare, clone's CLONE_NEW*)
// or joins another's (setns), as Linux's nsproxy: every combination Linux
// allows is a Jail with some parts new and the rest shared, and a Burrow
// jail is one whose every part is new. Each part has the inode number its
// /proc/<pid>/ns link names. Only CAP_SYS_ADMIN makes or joins one; since
// W41-S08 that is CAP_SYS_ADMIN in the caller's user namespace (anyone may
// make a user namespace, which is the cred's, not the jail's: userns.go),
// and every part records the user namespace that owns it, whose
// capabilities act on it. The time namespace is EINVAL.
// Docs: docs/04-plan/waves/WAVE-39-jails.md, WAVE-41-oci-podman.md (S08).

import (
	"io/fs"
	"sync"
	"sync/atomic"
	"syscall"

	"burrow/kernel/cgroup"
	"burrow/kernel/vfs"
)

// Linux's CLONE_NEW* flags.
const (
	cloneNewTime   = 0x80
	cloneNewNS     = 0x20000
	cloneNewCgroup = 0x02000000
	cloneNewUTS    = 0x04000000
	cloneNewIPC    = 0x08000000
	cloneNewUser   = 0x10000000
	cloneNewPID    = 0x20000000
	cloneNewNet    = 0x40000000
	cloneNewAll    = cloneNewTime | cloneNewNS | cloneNewCgroup | cloneNewUTS | cloneNewIPC | cloneNewUser | cloneNewPID | cloneNewNet
	cloneNewServed = cloneNewNS | cloneNewUTS | cloneNewIPC | cloneNewPID | cloneNewCgroup | cloneNewNet
	cloneSysvsem   = 0x40000
)

// nsKinds are the parts /proc/<pid>/ns lists, in Linux's order, with the
// inode number of the first jail's (Linux's numbers for the initial ones).
var nsKinds = []struct {
	name  string
	flag  uint64
	first uint64
}{{"cgroup", cloneNewCgroup, 4026531835}, {"ipc", cloneNewIPC, 4026531839}, {"mnt", cloneNewNS, 4026531841}, {"net", cloneNewNet, 4026531840}, {"pid", cloneNewPID, 4026531836},
	{"pid_for_children", cloneNewPID, 4026531836}, {"user", cloneNewUser, 4026531837}, {"uts", cloneNewUTS, 4026531838}}

var lastNS atomic.Uint64 // new parts' numbers, after Linux's initial ones

func init() { lastNS.Store(4026532159) }

type mntNS struct {
	id    uint64
	files fs.FS   // a *vfs.VFS view, or a plain tree in tests
	owner *userNS // W41-S08: nil is the initial user namespace
}

type utsNS struct {
	id                   uint64
	owner                *userNS // W41-S08
	mu                   sync.Mutex
	hostname, domainname string // uname's names (hostname.go; "" until set)
}

type ipcNS struct {
	id       uint64
	owner    *userNS // W41-S08
	shmNames shmTab  // /dev/shm (shm.go, W18-S03)
	sysv     sysvTab // SysV shared memory segments (sysv.go, W18-S04)
	sems     semTab  // SysV semaphores (sem.go, W23-S06)
}

// Jail is a process's set of parts; never changed once made (a new set is
// made instead), so it may be read without a lock.
type Jail struct {
	mnt *mntNS
	uts *utsNS
	ipc *ipcNS
	pid *pidNS // pid_for_children (W39-S03): where its children are made; nil is the maker's own
	cg  *cgNS  // the cgroup namespace (W39-S04): its root group; nil is the tree's root
	net *netNS // the network namespace (W39-S06, netns.go); nil is the first
	// user is the user namespace a clone's child enters (W41-S08): the
	// cred's, not the jail's, so forkFollowed moves it there and drops it
	user *userNS
}

// cgNS is a cgroup namespace: the group its processes see as "/".
type cgNS struct {
	id    uint64
	root  *cgroup.Group
	owner *userNS // W41-S08
}

// newRootJail is the first jail, over the system's tree.
func newRootJail(files fs.FS) *Jail {
	return &Jail{mnt: &mntNS{id: nsFirst("mnt"), files: files}, uts: &utsNS{id: nsFirst("uts")},
		ipc: &ipcNS{id: nsFirst("ipc")}}
}

// nsFirst is the first namespace's number of a kind.
func nsFirst(kind string) uint64 {
	for _, k := range nsKinds {
		if k.name == kind {
			return k.first
		}
	}
	return 0
}

// part is the id of j's part of kind (pid: the space p is in, W39-S03).
func (j *Jail) part(kind string, p *Process) uint64 {
	switch kind {
	case "cgroup":
		if j.cg != nil {
			return j.cg.id
		}
		return nsFirst("cgroup")
	case "net":
		return p.leaderNet().id // W41-S07: the leader thread's, as Linux's /proc/<pid>/ns
	case "pid":
		return p.pidSpace().id
	case "pid_for_children":
		return j.kids(p).id
	case "ipc":
		return j.ipc.id
	case "mnt":
		return j.mnt.id
	case "uts":
		return j.uts.id
	case "user": // W41-S08: the cred's (userns.go)
		c := p.Cred()
		return c.userNS().id
	}
	return 0
}

// with is j with a new part for each CLONE_NEW* in flags, owned by owner.
func (j *Jail) with(flags uint64, owner *userNS) (*Jail, error) {
	n := *j
	if flags&cloneNewNS != 0 {
		v, isV := j.mnt.files.(interface {
			NewView() *vfs.VFS
			NewViewLocked() *vfs.VFS
		})
		if !isV {
			return nil, syscall.EINVAL
		}
		n.mnt = &mntNS{id: lastNS.Add(1), owner: owner}
		if owner != j.mnt.owner { // a user namespace's root (BUG-0326)
			n.mnt.files = v.NewViewLocked()
		} else {
			n.mnt.files = v.NewView()
		}
	}
	if flags&cloneNewUTS != 0 {
		j.uts.mu.Lock()
		n.uts = &utsNS{id: lastNS.Add(1), hostname: j.uts.hostname, domainname: j.uts.domainname, owner: owner}
		j.uts.mu.Unlock()
	}
	if flags&cloneNewIPC != 0 {
		n.ipc = &ipcNS{id: lastNS.Add(1), owner: owner}
	}
	return &n, nil
}

// joined is j with from's parts of the kinds flags names.
func (j *Jail) joined(from *Jail, flags uint64) *Jail {
	n := *j
	if flags&cloneNewNS != 0 {
		n.mnt = from.mnt
	}
	if flags&cloneNewUTS != 0 {
		n.uts = from.uts
	}
	if flags&cloneNewIPC != 0 {
		n.ipc = from.ipc
	}
	if flags&cloneNewPID != 0 {
		n.pid = from.pid
	}
	if flags&cloneNewCgroup != 0 {
		n.cg = from.cg
	}
	if flags&cloneNewNet != 0 {
		n.net = from.net
	}
	return &n
}

// owners are the user namespaces owning j's parts of the kinds flags names
// (W41-S08). A part j lacks is the initial one (net, cgroup) or the
// maker's own (pid), owned by the initial user namespace: never skipped.
func (j *Jail) owners(flags uint64) []*userNS {
	var out []*userNS
	add := func(want uint64, o *userNS) {
		if flags&want != 0 {
			out = append(out, ownerOf(o))
		}
	}
	var mnt, uts, ipc, pid, cg, net *userNS
	if j.mnt != nil {
		mnt = j.mnt.owner
	}
	if j.uts != nil {
		uts = j.uts.owner
	}
	if j.ipc != nil {
		ipc = j.ipc.owner
	}
	if j.pid != nil {
		pid = j.pid.owner
	}
	if j.cg != nil {
		cg = j.cg.owner
	}
	if j.net != nil {
		net = j.net.owner
	}
	add(cloneNewNS, mnt)
	add(cloneNewUTS, uts)
	add(cloneNewIPC, ipc)
	add(cloneNewPID, pid)
	add(cloneNewCgroup, cg)
	add(cloneNewNet, net)
	return out
}

// jail is the process's jail.
func (p *Process) jail() *Jail {
	if j := p.jailPtr.Load(); j != nil {
		return j
	}
	return p.sys.rootJail
}

// files is the process's file tree: its mount namespace's view.
func (p *Process) files() fs.FS { return p.jail().mnt.files }

// mayNamespace says whether c may make namespaces of flags: CAP_SYS_ADMIN
// in c's user namespace (W41-S08: c already in a new one flags asks for)
// for all but the user namespace, which needs none.
func mayNamespace(c *Cred, flags uint64) int64 {
	switch {
	case flags&cloneNewAll&^(cloneNewServed|cloneNewUser) != 0:
		return -int64(syscall.EINVAL) // the time namespace
	case flags&cloneNewAll&^cloneNewUser != 0 && !c.nsCapable(c.User, capSysAdmin):
		return -int64(syscall.EPERM)
	}
	return 0
}
