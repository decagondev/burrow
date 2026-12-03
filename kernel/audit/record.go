// Package audit is the Go kernel's security record (W37): who did what to
// which object and with what result, as one JSON line per record (sorted
// keys, so a hash can later cover a canonical form). record.go is a
// record's shape; log.go keeps them for readers; filter.go decides which
// calls are recorded; dev.go is /dev/audit. It never imports kernel/proc
// (which fills Subjects and calls Emit) and never decides who may read the
// record (devfs's mode and kernel/proc do).
// Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import "encoding/json"

// Record types.
const (
	TypeSyscall  = "syscall"  // a call a filter asked for, with what its points noted
	TypeAudit    = "audit"    // audit's own start, configuration and losses
	TypePower    = "power"    // a restart or power-off (reboot.go)
	TypeSeccomp  = "seccomp"  // a seccomp filter's kill, or an answer it asked to log (W38-S02)
	TypeLandlock = "landlock" // an access a Landlock domain refused (W38-S03)
	TypePledge   = "pledge"   // a call outside a process's promises (W38-S04)
	TypeWX       = "wx"       // writable and executable memory asked for (W38-S05)
)

// Unset is an auid or session id never set (Linux's (uid_t)-1).
const Unset = ^uint32(0)

// Subject is who a record is about. Fields are in the order JSON prints
// them, which is sorted, so a record's bytes depend only on its values.
type Subject struct {
	AUID  uint32 `json:"auid"`
	Comm  string `json:"comm"`
	EGID  uint32 `json:"egid"`
	EUID  uint32 `json:"euid"`
	Exe   string `json:"exe"`
	FSGID uint32 `json:"fsgid"`
	FSUID uint32 `json:"fsuid"`
	GID   uint32 `json:"gid"`
	Jail  string `json:"jail,omitempty"` // W39-S08: the jail it runs in (its cgroup under /jails, or since W41-S10 a container's hostname, ADR-0019); absent outside one
	PID   int    `json:"pid"`
	PPID  int    `json:"ppid"`
	SES   uint32 `json:"ses"`
	SGID  uint32 `json:"sgid"`
	SUID  uint32 `json:"suid"`
	TID   int    `json:"tid"`
	TTY   string `json:"tty"`
	UID   uint32 `json:"uid"`
	// NSUID is the real uid as the process's user namespace names it,
	// absent in the initial one (W41-S08; the ids above are the kernel's)
	NSUID *uint32 `json:"ns_uid,omitempty"`
	// CapEff is the writer's effective capabilities, never recorded:
	// /dev/audit's control lines need CAP_AUDIT_CONTROL and its user
	// records CAP_AUDIT_WRITE (W38-S01). A nil Subject is the kernel's.
	CapEff uint64 `json:"-"`
}

// Linux's capability numbers audit asks about.
const (
	capAuditWrite   = 29
	capAuditControl = 30
)

// may says whether s holds capability cap; the kernel (nil) always does.
func (s *Subject) may(cap int) bool { return s == nil || s.CapEff&(1<<cap) != 0 }

// Fields are a record's own facts (the call, its result, what its points
// noted). encoding/json sorts a map's keys.
type Fields map[string]any

// encode is one record as a line: seq, time (Unix nanoseconds), type, the
// subject under "subj" when there is one, and fields at the top level
// (fields never take those four names).
func encode(seq uint64, nowNS int64, typ string, subj *Subject, f Fields) []byte {
	m := make(map[string]any, len(f)+4)
	for k, v := range f {
		m[k] = v
	}
	m["seq"], m["time"], m["type"] = seq, nowNS, typ
	if subj != nil {
		m["subj"] = subj
	}
	b, err := json.Marshal(m)
	if err != nil { // a field the kernel built that JSON cannot hold: say so, never drop it
		b, _ = json.Marshal(map[string]any{"seq": seq, "time": nowNS, "type": typ, "error": err.Error()})
	}
	return append(b, '\n')
}
