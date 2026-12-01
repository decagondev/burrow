package proc

// caps.go - capget(2) and capset(2), and the io_uring calls refused
// (W31-S01: Node's census). Since W38-S01 they read and change the real
// sets (capability.go): capget any process's, capset only the caller's,
// with Linux's rules. Node asks (node_credentials.cc) whether it holds only
// CAP_NET_BIND_SERVICE before trusting its environment in a set-id start.
// libuv tries io_uring for file operations first and falls back to its
// thread pool when io_uring_setup fails; Burrow answers ENOSYS, as a Linux
// built without io_uring does. Never changes another process's credentials.
// Docs: POSIX_COVERAGE.md (Processes), WAVE-31-node.md.

import (
	"encoding/binary"
	"syscall"
)

const (
	capVersion1   = 0x19980330 // _LINUX_CAPABILITY_VERSION_1: one 32-bit set
	capVersion2   = 0x20071026 // _LINUX_CAPABILITY_VERSION_2, deprecated: two
	capVersion3   = 0x20080522 // _LINUX_CAPABILITY_VERSION_3: two
	capLast       = 40         // CAP_CHECKPOINT_RESTORE, Linux's last
	capHeaderSize = 8          // struct __user_cap_header_struct
	capDataSize   = 12         // struct __user_cap_data_struct
)

// capWords is how many 32-bit sets a header's version carries, or 0 for a
// version Linux does not know.
func capWords(version uint32) int {
	switch version {
	case capVersion1:
		return 1
	case capVersion2, capVersion3:
		return 2
	}
	return 0
}

// capTarget reads the header: the process it names (0 is the caller) and
// how many sets its version carries. An unknown version is answered as
// Linux does: the version it prefers is written back and the call is
// EINVAL.
func (p *Process) capTarget(hdr uint64) (*Process, int, int64) {
	var h [capHeaderSize]byte
	if err := p.mem.CopyIn(hdr, h[:]); err != nil {
		return nil, 0, -int64(syscall.EFAULT)
	}
	words := capWords(binary.LittleEndian.Uint32(h[:]))
	if words == 0 {
		binary.LittleEndian.PutUint32(h[:], capVersion3)
		if err := p.mem.CopyOut(hdr, h[:4]); err != nil {
			return nil, 0, -int64(syscall.EFAULT)
		}
		return nil, 0, -int64(syscall.EINVAL)
	}
	pid := int32(binary.LittleEndian.Uint32(h[4:]))
	if pid < 0 {
		return nil, 0, -int64(syscall.EINVAL)
	}
	if pid > 0 { // W39-S03: the caller's number
		g := p.in(int(pid))
		if g == 0 {
			return nil, 0, -int64(syscall.ESRCH)
		}
		pid = int32(g)
	}
	if pid == 0 || int(pid) == p.PID {
		return p, words, 0
	}
	p.sys.mu.Lock()
	q := p.sys.byPID[int(pid)]
	p.sys.mu.Unlock()
	if q == nil {
		return nil, 0, -int64(syscall.ESRCH)
	}
	return q, words, 0
}

// capget(header, data): any process's effective, permitted and
// inheritable sets, one word of each per 32 capabilities.
func sysCapgetFn(p *Process, a [6]uint64) (int64, bool) {
	q, words, errno := p.capTarget(a[0])
	if errno == -int64(syscall.EINVAL) && a[1] == 0 {
		return ok(0) // W41-S01: asking for the version only (capTarget wrote it), as Linux answers
	}
	if errno != 0 {
		return ok(errno)
	}
	if a[1] == 0 { // only asking for the version
		return ok(0)
	}
	c := q.Cred()
	sets := [3]uint64{c.Caps.eff(), c.Caps.perm(), c.Caps.inh}
	b := make([]byte, words*capDataSize)
	for i := range words {
		for j, set := range sets {
			binary.LittleEndian.PutUint32(b[i*capDataSize+4*j:], uint32(set>>(32*i)))
		}
	}
	if err := p.mem.CopyOut(a[1], b); err != nil {
		return ok(-int64(syscall.EFAULT))
	}
	return ok(0)
}

// capset(header, data): the caller's own sets only (EPERM for another),
// by capability.go's setCaps rules; a version-1 header sets the upper
// word to nothing, as Linux does.
func sysCapsetFn(p *Process, a [6]uint64) (int64, bool) {
	q, words, errno := p.capTarget(a[0])
	if errno != 0 {
		return ok(errno)
	}
	if q != p {
		return ok(-int64(syscall.EPERM))
	}
	b := make([]byte, words*capDataSize)
	if err := p.mem.CopyIn(a[1], b); err != nil {
		return ok(-int64(syscall.EFAULT))
	}
	var sets [3]uint64 // effective, permitted, inheritable
	for i := range words {
		for j := range sets {
			sets[j] |= uint64(binary.LittleEndian.Uint32(b[i*capDataSize+4*j:])) << (32 * i)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	n := p.cred.clone()
	if !n.setCaps(sets[0], sets[1], sets[2]) {
		return ok(-int64(syscall.EPERM))
	}
	p.cred = n
	return ok(0)
}

// io_uring_setup, io_uring_enter, io_uring_register: ENOSYS.
func sysIOUringFn(*Process, [6]uint64) (int64, bool) { return ok(-int64(syscall.ENOSYS)) }

func init() {
	table[125] = sysCapgetFn
	table[126] = sysCapsetFn
	for _, nr := range []uint64{425, 426, 427} {
		table[nr] = sysIOUringFn
	}
}
