// fields.go - a rule's -F and -C words (W37-S03): which operators and
// values each field takes, as auditctl and the kernel take them (ids as
// numbers, "-1" or "unset"; exit as a number or -ENAME; a0..a3 in any
// base; arch only b64, the one ABI Burrow serves), and how Rule.String
// lists a rule as Linux's auditctl -l prints it. Never resolves a user
// name: auditctl does that before the line reaches the kernel.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import (
	"fmt"
	"strconv"
	"strings"
)

const archB64 = 0xC000003E // AUDIT_ARCH_X86_64

func (r *Rule) addField(s string) error {
	name, o, val, err := splitOp(s)
	if err != nil {
		return err
	}
	k, ok := kindOf(name)
	if !ok {
		return errf("-F %s: no field %q on Burrow", s, name)
	}
	c := cond{k: k, op: o}
	eqOnly := func() error {
		if o != opEq {
			return errf("-F %s: %s takes only =", s, name)
		}
		return nil
	}
	switch {
	case k == kKey:
		if err := eqOnly(); err != nil {
			return err
		}
		return r.addKey(val)
	case k == kPath || k == kDir:
		if err := eqOnly(); err != nil {
			return err
		}
		if !strings.HasPrefix(val, "/") {
			return errf("-F %s: a path from the root", s)
		}
		c.s = trimSlash(val)
	case k == kPerm:
		if err := eqOnly(); err != nil {
			return err
		}
		if c.v, err = parsePerm(val); err != nil {
			return err
		}
	case k == kExe:
		if o != opEq && o != opNe {
			return errf("-F %s: exe takes = or !=", s)
		}
		c.s = val
	case k == kArch:
		if o != opEq && o != opNe {
			return errf("-F %s: arch takes = or !=", s)
		}
		if val != "b64" && val != "x86_64" {
			return errf("-F %s: Burrow serves only b64", s)
		}
		c.v = archB64
	case k == kExit:
		n, err := parseExit(val)
		if err != nil {
			return errf("-F %s: %v", s, err)
		}
		c.v = uint64(n)
	case k == kSuccess:
		if (o != opEq && o != opNe) || (val != "0" && val != "1") {
			return errf("-F %s: success=0 or success=1", s)
		}
		c.v = uint64(val[0] - '0')
	default: // ids, pids, the session, a0..a3
		n, err := parseU32(val, k >= kA0 && k <= kA3)
		if err != nil {
			return errf("-F %s: %v", s, err)
		}
		c.v = n
	}
	r.conds = append(r.conds, c)
	return nil
}

func parseU32(v string, anyBase bool) (uint64, error) {
	if v == "unset" || v == "-1" {
		return uint64(Unset), nil
	}
	base := 10
	if anyBase {
		base = 0
	}
	n, err := strconv.ParseUint(v, base, 32)
	if err != nil {
		return 0, fmt.Errorf("%q is not a 32-bit number", v)
	}
	return n, nil
}

func parseExit(v string) (int64, error) {
	if strings.HasPrefix(v, "-E") {
		if n, ok := errnoNames[v[1:]]; ok {
			return -int64(n), nil
		}
		return 0, fmt.Errorf("no errno %s", v[1:])
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number or -ENAME", v)
	}
	return n, nil
}

// comparePairs are the -C pairs Linux's AUDIT_COMPARE_* allow, each in
// the order it lists them.
var comparePairs = [][2]kind{
	{kUID, kAUID}, {kUID, kEUID}, {kUID, kFSUID}, {kUID, kSUID}, {kAUID, kFSUID}, {kAUID, kSUID},
	{kAUID, kEUID}, {kEUID, kSUID}, {kEUID, kFSUID}, {kSUID, kFSUID}, {kGID, kEGID}, {kGID, kFSGID},
	{kGID, kSGID}, {kEGID, kSGID}, {kEGID, kFSGID}, {kSGID, kFSGID},
}

func (r *Rule) addCompare(s string) error {
	a, o, b, err := splitOp(s)
	if err != nil {
		return err
	}
	if o != opEq && o != opNe {
		return errf("-C %s: = or !=", s)
	}
	ka, ok1 := kindOf(a)
	kb, ok2 := kindOf(b)
	for _, p := range comparePairs {
		if ok1 && ok2 && (p == [2]kind{ka, kb} || p == [2]kind{kb, ka}) {
			r.conds = append(r.conds, cond{k: kCompare, op: o, a: p[0], b: p[1]})
			return nil
		}
	}
	return errf("-C %s: not a pair of the subject's ids", s)
}

// String lists r as auditctl -l prints it.
func (r *Rule) String() string {
	if r.isWatch() {
		return r.watchString()
	}
	var b strings.Builder
	b.WriteString("-a ")
	if r.Never {
		b.WriteString("never,exit")
	} else if r.Deny {
		b.WriteString("always,deny")
	} else {
		b.WriteString("always,exit")
	}
	for _, c := range r.conds {
		if c.k == kArch {
			fmt.Fprintf(&b, " -F arch%sb64", c.op)
		}
	}
	if r.all {
		b.WriteString(" -S all")
	} else {
		b.WriteString(" -S " + strings.Join(r.sortedCalls(), ","))
	}
	for _, c := range r.conds {
		switch c.k {
		case kArch:
		case kKey:
			for _, k := range r.keys {
				b.WriteString(" -F key=" + k)
			}
		case kCompare:
			fmt.Fprintf(&b, " -C %s%s%s", c.a, c.op, c.b)
		default:
			fmt.Fprintf(&b, " -F %s%s%s", c.k, c.op, c.value())
		}
	}
	return b.String()
}

func (c cond) value() string {
	switch {
	case c.k == kPath || c.k == kDir || c.k == kExe:
		return c.s
	case c.k == kPerm:
		return permString(c.v)
	case c.k >= kA0 && c.k <= kA3:
		return fmt.Sprintf("0x%X", c.v)
	case c.k == kExit:
		n := int64(c.v)
		for name, e := range errnoNames {
			if n == -int64(e) {
				return "-" + name
			}
		}
		return strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(int64(int32(uint32(c.v))), 10) // unset is -1
}

func permString(p uint64) string {
	var b strings.Builder
	for _, x := range []struct {
		bit uint64
		c   byte
	}{{PermRead, 'r'}, {PermWrite, 'w'}, {PermExec, 'x'}, {PermAttr, 'a'}} {
		if p&x.bit != 0 {
			b.WriteByte(x.c)
		}
	}
	return b.String()
}

// isWatch: every call, only path or dir, perm and keys, and a perm (as
// auditctl-listing.c's is_watch).
func (r *Rule) isWatch() bool {
	if !r.all || r.Never {
		return false
	}
	perm := false
	for _, c := range r.conds {
		switch c.k {
		case kPath, kDir, kKey:
		case kPerm:
			perm = true
		default:
			return false
		}
	}
	return perm
}

func (r *Rule) watchString() string {
	var b strings.Builder
	for _, c := range r.conds {
		if c.k == kPath || c.k == kDir {
			b.WriteString("-w " + c.s)
		}
	}
	for _, c := range r.conds {
		if c.k == kPerm {
			b.WriteString(" -p " + permString(c.v))
		}
	}
	for _, k := range r.keys {
		b.WriteString(" -k " + k)
	}
	return b.String()
}
