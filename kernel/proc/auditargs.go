package proc

// auditargs.go - what a recorded call's arguments name (W37-S02), read
// from the caller's memory as Linux's audit reads them for its PATH,
// SOCKADDR and EXECVE records: before the call, each path ("path",
// "path2"; with "dirfd" when relative to a descriptor, "cwd" when relative
// to the working directory), a socket address ("saddr") and execve's argv;
// after it, an accepted peer. A bad pointer is recorded as unreadable,
// never failed: the call itself reports its EFAULT. Never resolves a path
// (the record says what was asked, not what it reached).
// Docs: docs/04-plan/waves/WAVE-37-audit.md.

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"strings"

	"burrow/kernel/audit"
)

// argPaths says which arguments are paths: path index, and for *at calls
// the dirfd's index (-1: none). Linux's x86-64 numbers.
type pathArg struct{ path, dirfd int }

var auditPaths = map[uint64][]pathArg{
	2: {{0, -1}}, 4: {{0, -1}}, 6: {{0, -1}}, 21: {{0, -1}}, 59: {{0, -1}}, // open stat lstat access execve
	76: {{0, -1}}, 80: {{0, -1}}, 82: {{0, -1}, {1, -1}}, 83: {{0, -1}}, // truncate chdir rename mkdir
	84: {{0, -1}}, 85: {{0, -1}}, 86: {{0, -1}, {1, -1}}, 87: {{0, -1}}, // rmdir creat link unlink
	88: {{0, -1}, {1, -1}}, 89: {{0, -1}}, 90: {{0, -1}}, 92: {{0, -1}}, // symlink readlink chmod chown
	94: {{0, -1}}, 133: {{0, -1}}, 161: {{0, -1}}, // lchown mknod chroot
	257: {{1, 0}}, 258: {{1, 0}}, 259: {{1, 0}}, 260: {{1, 0}}, 262: {{1, 0}}, // openat mkdirat mknodat fchownat newfstatat
	263: {{1, 0}}, 264: {{1, 0}, {3, 2}}, 265: {{1, 0}, {3, 2}}, 266: {{0, -1}, {2, 1}}, // unlinkat renameat linkat symlinkat
	267: {{1, 0}}, 268: {{1, 0}}, 269: {{1, 0}}, 280: {{1, 0}}, 316: {{1, 0}, {3, 2}}, // readlinkat fchmodat faccessat utimensat renameat2
	322: {{1, 0}}, 332: {{1, 0}}, 437: {{1, 0}}, 439: {{1, 0}}, // execveat statx openat2 faccessat2
	132: {{0, -1}}, 235: {{0, -1}}, 261: {{1, 0}}, 452: {{1, 0}}, // utime utimes futimesat fchmodat2 (S03)
	188: {{0, -1}}, 189: {{0, -1}}, 191: {{0, -1}}, 192: {{0, -1}}, // setxattr lsetxattr getxattr lgetxattr
	194: {{0, -1}}, 195: {{0, -1}}, 197: {{0, -1}}, 198: {{0, -1}}, // listxattr llistxattr removexattr lremovexattr
	163: {{0, -1}}, 167: {{0, -1}}, // acct swapon
}

// auditNoFollow are the calls whose path is the name itself, a final link
// not followed (the rest follow it, unless their flags say otherwise).
var auditNoFollow = map[uint64]bool{6: true, 82: true, 83: true, 84: true, 86: true, 87: true, 88: true,
	89: true, 94: true, 133: true, 189: true, 192: true, 195: true, 198: true, 258: true, 259: true,
	263: true, 264: true, 265: true, 266: true, 267: true, 316: true}

// Socket addresses: bind, connect (address, length); sendto's at 4 and 5.
var auditAddrs = map[uint64][2]int{49: {1, 2}, 42: {1, 2}, 44: {4, 5}}

const (
	auditExecve, auditExecveat = 59, 322
	auditAccept, auditAccept4  = 43, 288
	auditArgvMax               = 64   // arguments kept of an execve
	auditStringMax             = 4096 // PATH_MAX
	auditAddrMax               = 128  // sizeof(struct sockaddr_storage)
)

// auditBefore records what a call's arguments name before it runs.
func (p *Process) auditBefore(nr uint64, a [6]uint64, f audit.Fields) {
	for i, pa := range auditPaths[nr] {
		key := "path"
		if i > 0 {
			key = "path2"
		}
		path := p.auditString(a[pa.path])
		f[key] = path
		if len(path) > 0 && path[0] != '/' {
			if pa.dirfd >= 0 && int32(a[pa.dirfd]) != atFDCWD {
				f["dirfd"] = int32(a[pa.dirfd])
			} else {
				f["cwd"] = p.workDir()
			}
		}
	}
	if ai, ok := auditAddrs[nr]; ok && a[ai[0]] != 0 {
		f["saddr"] = p.auditSockaddr(a[ai[0]], a[ai[1]])
	}
	if nr == auditExecve || nr == auditExecveat {
		argvAt := a[1]
		if nr == auditExecveat {
			argvAt = a[2]
		}
		budget := auditArgvMax * auditStringMax
		if argv, err := p.strings(argvAt, &budget); err == nil {
			f["argv"] = argv[:min(len(argv), auditArgvMax)]
		}
	}
}

// auditAfter records what a call gave back: an accepted peer's address.
func (p *Process) auditAfter(nr uint64, a [6]uint64, res int64, f audit.Fields) {
	if (nr == auditAccept || nr == auditAccept4) && res >= 0 && a[1] != 0 && a[2] != 0 {
		var l [4]byte
		if p.mem.CopyIn(a[2], l[:]) == nil {
			f["saddr"] = p.auditSockaddr(a[1], uint64(binary.LittleEndian.Uint32(l[:])))
		}
	}
}

// auditPerm is the call's perm classes (an open's from its flags).
func (p *Process) auditPerm(nr uint64, a [6]uint64) uint8 {
	var flags uint64
	switch nr {
	case 2: // open
		flags = a[1]
	case 257: // openat
		flags = a[2]
	case 437: // openat2: struct open_how's flags first
		var b [8]byte
		if p.mem.CopyIn(a[2], b[:]) == nil {
			flags = binary.LittleEndian.Uint64(b[:])
		}
	}
	return audit.PermOf(nr, flags)
}

// auditResolve is each path the call names, as the tree knows it before
// the call (links followed as the call would, a missing last part kept),
// for watches and path rules; a name that cannot be walked is left out.
func (p *Process) auditResolve(nr uint64, a [6]uint64) []string {
	r, ok := p.sys.files.(resolver)
	var out []string
	for _, pa := range auditPaths[nr] {
		name, err := p.mem.CString(a[pa.path], auditStringMax)
		if err != nil {
			continue
		}
		dirfd := uint64(atFDCWDArg)
		if pa.dirfd >= 0 {
			dirfd = a[pa.dirfd]
		}
		raw, err := p.rawPath(dirfd, name)
		if err != nil {
			continue
		}
		res := cleanPath(raw)
		if ok {
			if res, err = r.ResolveAs(raw, !auditNoFollow[nr], p.caller(), nil); err != nil {
				continue
			}
		}
		out = append(out, fromRoot(res))
	}
	return out
}

// fromRoot turns an io/fs path into one from the root.
func fromRoot(name string) string {
	if name == "." || name == "" {
		return "/"
	}
	return "/" + strings.TrimPrefix(name, "/")
}

func (p *Process) auditString(va uint64) string {
	s, err := p.mem.CString(va, auditStringMax)
	if err != nil {
		return fmt.Sprintf("(unreadable: %v)", err)
	}
	return s
}

func (p *Process) workDir() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cwd
}

// auditSockaddr is "unix <path>", "inet 1.2.3.4:80", "inet6 [::1]:80", or
// the family's number.
func (p *Process) auditSockaddr(va, n uint64) string {
	b := make([]byte, min(n, auditAddrMax))
	if len(b) < 2 || p.mem.CopyIn(va, b) != nil {
		return "(unreadable)"
	}
	switch fam := binary.LittleEndian.Uint16(b); {
	case fam == 1: // AF_UNIX: a path, or an abstract name after a NUL
		name := b[2:]
		for i, c := range name {
			if c == 0 && i > 0 {
				name = name[:i]
				break
			}
		}
		return fmt.Sprintf("unix %q", name)
	case fam == 2 && len(b) >= 8: // AF_INET
		ip := netip.AddrFrom4([4]byte(b[4:8]))
		return "inet " + netip.AddrPortFrom(ip, binary.BigEndian.Uint16(b[2:])).String()
	case fam == 10 && len(b) >= 24: // AF_INET6
		ip := netip.AddrFrom16([16]byte(b[8:24]))
		return "inet6 " + netip.AddrPortFrom(ip, binary.BigEndian.Uint16(b[2:])).String()
	default:
		return fmt.Sprintf("family %d", fam)
	}
}
