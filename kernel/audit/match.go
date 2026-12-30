// match.go - whether a finished call matches a rule (W37-S03): its
// number, the subject's ids after it, its first four arguments, its
// result, the paths it named (resolved by the caller, kernel/proc) and
// the perm classes it falls in, which are Linux's (include/asm-generic/
// audit_*.h): x for execve, w for the calls that write a directory or
// truncate and for an open for writing, a for the calls that change
// attributes, r for an open for reading and the calls that read links
// and extended attributes. A call on a descriptor names no path, so
// fchmod meets a watch only through a call rule. Never runs a call.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import "strings"

// Call is a finished call as rules see it.
type Call struct {
	Subj   *Subject
	NR     uint64
	Args   [4]uint64
	Result int64
	Exited bool     // exit_group: no result
	Paths  []string // resolved, from the root
	Perm   uint8    // PermOf
}

var (
	classExec  = []string{"execve", "execveat"}
	classWrite = []string{"rename", "mkdir", "rmdir", "creat", "link", "unlink", "symlink", "mknod",
		"mkdirat", "mknodat", "unlinkat", "renameat", "linkat", "symlinkat", "renameat2",
		"truncate", "ftruncate", "acct", "swapon", "quotactl"}
	classAttr = []string{"chmod", "fchmod", "chown", "fchown", "lchown", "setxattr", "lsetxattr",
		"fsetxattr", "removexattr", "lremovexattr", "fremovexattr", "fchownat", "fchmodat",
		"fchmodat2", "utime", "utimes", "futimesat", "utimensat"}
	classRead = []string{"readlink", "readlinkat", "quotactl", "listxattr", "llistxattr",
		"flistxattr", "getxattr", "lgetxattr", "fgetxattr"}
	classOpen = []string{"open", "openat", "openat2"}
)

var permCalls [16]calls // the calls each perm mask can match

func init() {
	for bit, names := range map[uint8][]string{PermExec: classExec, PermWrite: append(classWrite, classOpen...),
		PermAttr: classAttr, PermRead: append(classRead, classOpen...)} {
		for m := range permCalls {
			if m&int(bit) != 0 {
				for _, n := range names {
					permCalls[m].set(callNames[n])
				}
			}
		}
	}
}

func inClass(nr uint64, names []string) bool {
	for _, n := range names {
		if callNames[n] == nr {
			return true
		}
	}
	return false
}

// CallName is call nr's name, "" for one the table lacks (W58-S02).
func CallName(nr uint64) string {
	for n, v := range callNames {
		if v == nr {
			return n
		}
	}
	return ""
}

// PermOf is a call's perm classes; openFlags are an open's flags.
func PermOf(nr, openFlags uint64) uint8 {
	var p uint8
	switch {
	case inClass(nr, classOpen):
		switch openFlags & 3 { // O_ACCMODE, as ACC_MODE
		case 0:
			p = PermRead
		case 1:
			p = PermWrite
		default:
			p = PermRead | PermWrite
		}
		return p
	case inClass(nr, classExec):
		return PermExec
	}
	if inClass(nr, classWrite) {
		p |= PermWrite
	}
	if inClass(nr, classAttr) {
		p |= PermAttr
	}
	if inClass(nr, classRead) {
		p |= PermRead
	}
	return p
}

// mayMatch is the set of calls r could record.
func (r *Rule) mayMatch() calls {
	if !r.all {
		return r.nrs
	}
	for _, c := range r.conds {
		if c.k == kPerm {
			return permCalls[c.v&15]
		}
	}
	var all calls
	for i := range all {
		all[i] = ^uint64(0)
	}
	return all
}

func (r *Rule) needsPaths() bool {
	for _, c := range r.conds {
		if c.k == kPath || c.k == kDir {
			return true
		}
	}
	return false
}

func (r *Rule) match(c *Call) bool {
	if !r.all && !r.nrs.has(c.NR) {
		return false
	}
	for _, f := range r.conds {
		if !f.match(r, c) {
			return false
		}
	}
	return true
}

func (f cond) match(r *Rule, c *Call) bool {
	s := c.Subj
	switch f.k {
	case kKey:
		return true
	case kArch:
		return f.op == opEq
	case kPerm:
		return uint64(c.Perm)&f.v != 0
	case kPath, kDir:
		return pathMatch(r.target, f.k == kDir, c.Paths)
	case kExe:
		return (s.Exe == f.s) == (f.op == opEq)
	case kExit:
		return !c.Exited && cmpSigned(c.Result, f.op, int64(f.v))
	case kSuccess:
		ok := c.Result >= 0 || c.Result < -4095
		return !c.Exited && (ok == (f.v == 1)) == (f.op == opEq)
	case kCompare:
		eq := idOf(s, f.a) == idOf(s, f.b)
		return eq == (f.op == opEq)
	case kA0, kA1, kA2, kA3:
		return cmpUnsigned(c.Args[f.k-kA0], f.op, f.v)
	}
	return cmpUnsigned(uint64(idOf(s, f.k)), f.op, f.v)
}

func idOf(s *Subject, k kind) uint32 {
	switch k {
	case kPID:
		return uint32(s.PID)
	case kPPID:
		return uint32(s.PPID)
	case kUID:
		return s.UID
	case kEUID:
		return s.EUID
	case kSUID:
		return s.SUID
	case kFSUID:
		return s.FSUID
	case kGID:
		return s.GID
	case kEGID:
		return s.EGID
	case kSGID:
		return s.SGID
	case kFSGID:
		return s.FSGID
	case kAUID:
		return s.AUID
	case kSES:
		return s.SES
	}
	return 0
}

func pathMatch(target string, dir bool, paths []string) bool {
	for _, p := range paths {
		if p == target || dir && (target == "/" || strings.HasPrefix(p, target+"/")) {
			return true
		}
	}
	return false
}

func cmpUnsigned(x uint64, o op, v uint64) bool {
	switch o {
	case opEq:
		return x == v
	case opNe:
		return x != v
	case opLt:
		return x < v
	case opGt:
		return x > v
	case opLe:
		return x <= v
	case opGe:
		return x >= v
	case opAnd:
		return x&v != 0
	case opAndAll:
		return x&v == v
	}
	return false
}

func cmpSigned(x int64, o op, v int64) bool {
	switch o {
	case opLt:
		return x < v
	case opGt:
		return x > v
	case opLe:
		return x <= v
	case opGe:
		return x >= v
	}
	return cmpUnsigned(uint64(x), o, uint64(v))
}
