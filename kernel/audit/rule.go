// rule.go - one audit rule in auditctl's words (W37-S03): "-a|-A
// always|never,exit" (or S06's "always,deny", deny.go) with -S calls, -F
// <field><op><value>, -C <field><op><field> and -k keys, or a watch "-w <path> -p rwxa -k key".
// parseRule turns the words into a Rule and Rule.String lists it as
// Linux's auditctl -l does (src/auditctl-listing.c: the head, the arch,
// -S in call-number order or "all", the fields in the order given with -1
// for an unset id, a watch as -w/-p/-k). A word it cannot honour is an
// error, never accepted and ignored (PIT-155): only the exit list, only
// b64, no object fields. Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// MaxSyscall bounds call numbers (Linux's x86-64 table ends below it).
const MaxSyscall = 512

const (
	maxFields   = 64  // AUDIT_MAX_FIELDS
	maxKeyBytes = 256 // AUDIT_MAX_KEY_LEN
)

type calls [MaxSyscall / 64]uint64

func (c *calls) set(nr uint64)      { c[nr/64] |= 1 << (nr % 64) }
func (c *calls) has(nr uint64) bool { return nr < MaxSyscall && c[nr/64]>>(nr%64)&1 != 0 }
func (c *calls) or(d *calls) {
	for i := range c {
		c[i] |= d[i]
	}
}

type op uint8

const (
	opEq op = iota
	opNe
	opLt
	opGt
	opLe
	opGe
	opAnd    // &: any of the bits
	opAndAll // &=: all of the bits
)

// opWords in the order auditctl looks for them in "<field><op><value>".
var opWords = []struct {
	s  string
	op op
}{{"!=", opNe}, {">=", opGe}, {"<=", opLe}, {"&=", opAndAll}, {"=", opEq}, {">", opGt}, {"<", opLt}, {"&", opAnd}}

func (o op) String() string {
	for _, w := range opWords {
		if w.op == o {
			return w.s
		}
	}
	return "?"
}

type kind uint8

const (
	kPID kind = iota
	kPPID
	kUID
	kEUID
	kSUID
	kFSUID
	kGID
	kEGID
	kSGID
	kFSGID
	kAUID
	kSES
	kA0
	kA1
	kA2
	kA3
	kExit
	kSuccess
	kArch
	kPath
	kDir
	kPerm
	kKey
	kExe
	kCompare
)

// kindNames are the names a rule may use; the first of each kind is the
// one a listing prints (auid, not loginuid).
var kindNames = []struct {
	s string
	k kind
}{{"pid", kPID}, {"ppid", kPPID}, {"uid", kUID}, {"euid", kEUID}, {"suid", kSUID}, {"fsuid", kFSUID},
	{"gid", kGID}, {"egid", kEGID}, {"sgid", kSGID}, {"fsgid", kFSGID}, {"auid", kAUID}, {"loginuid", kAUID},
	{"sessionid", kSES}, {"a0", kA0}, {"a1", kA1}, {"a2", kA2}, {"a3", kA3}, {"exit", kExit},
	{"success", kSuccess}, {"arch", kArch}, {"path", kPath}, {"dir", kDir}, {"perm", kPerm},
	{"key", kKey}, {"exe", kExe}}

func kindOf(s string) (kind, bool) {
	for _, n := range kindNames {
		if n.s == s {
			return n.k, true
		}
	}
	return 0, false
}

func (k kind) String() string {
	for _, n := range kindNames {
		if n.k == k {
			return n.s
		}
	}
	return "?"
}

func (k kind) isID() bool { return k >= kUID && k <= kAUID }

// Perm bits, as Linux's AUDIT_PERM_*.
const (
	PermExec  = 1
	PermWrite = 2
	PermRead  = 4
	PermAttr  = 8
)

type cond struct {
	k    kind
	op   op
	v    uint64 // a number; exit's is an int64's bits
	s    string // path, dir, exe
	a, b kind   // -C's two fields, in Linux's order
}

// Rule is one parsed rule.
type Rule struct {
	Never  bool
	Deny   bool   // always,deny: refused before the call (S06)
	all    bool   // every call (no -S, or -S all)
	nrs    calls  // the -S calls when !all
	conds  []cond // in the order given; a kKey cond marks where the keys go
	keys   []string
	watch  bool   // given as -w
	target string // a path or dir cond's path resolved (Filter.Resolve), else as given
}

// errf is a refusal of a rule's words.
func errf(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrRule}, a...)...)
}

// parseRule reads a rule from its words: "-a always,exit ..." or "-w ...".
func parseRule(w []string) (*Rule, error) {
	r := &Rule{all: true}
	if w[0] == "-w" {
		return parseWatch(w[1:])
	}
	if len(w) < 2 {
		return nil, errf("%s wants a list and an action", w[0])
	}
	switch w[1] {
	case "always,exit", "exit,always":
	case "never,exit", "exit,never":
		r.Never = true
	case "always,deny", "deny,always":
		r.Deny = true
	default:
		return nil, errf("%s %s: only the exit list, always or never, or always,deny", w[0], w[1])
	}
	for i := 2; i < len(w); i += 2 {
		if i+1 >= len(w) {
			return nil, errf("%s wants a value", w[i])
		}
		var err error
		switch v := w[i+1]; w[i] {
		case "-S":
			err = r.addCalls(v)
		case "-F":
			err = r.addField(v)
		case "-C":
			err = r.addCompare(v)
		case "-k":
			err = r.addKey(v)
		default:
			err = errf("%s %s", w[i], v)
		}
		if err != nil {
			return nil, err
		}
	}
	return r, r.check()
}

func parseWatch(w []string) (*Rule, error) {
	if len(w) == 0 || !strings.HasPrefix(w[0], "/") {
		return nil, errf("-w wants a path from the root")
	}
	r := &Rule{all: true, watch: true}
	r.conds = append(r.conds, cond{k: kPath, s: trimSlash(w[0])})
	perm := uint64(PermRead | PermWrite | PermExec | PermAttr)
	for i := 1; i < len(w); i += 2 {
		if i+1 >= len(w) {
			return nil, errf("%s wants a value", w[i])
		}
		switch w[i] {
		case "-p":
			p, err := parsePerm(w[i+1])
			if err != nil {
				return nil, err
			}
			perm = p
		case "-k":
			if err := r.addKey(w[i+1]); err != nil {
				return nil, err
			}
		default:
			return nil, errf("-w: %s %s", w[i], w[i+1])
		}
	}
	r.conds = append(r.conds[:1], append([]cond{{k: kPerm, v: perm}}, r.conds[1:]...)...)
	return r, nil
}

func trimSlash(p string) string {
	for len(p) > 1 && strings.HasSuffix(p, "/") {
		p = p[:len(p)-1]
	}
	return p
}

func parsePerm(s string) (uint64, error) {
	var p uint64
	for _, c := range s {
		bit := strings.IndexRune("xwra", c)
		if bit < 0 || s == "" {
			return 0, errf("perm %q: letters of rwxa", s)
		}
		p |= 1 << bit
	}
	if p == 0 {
		return 0, errf("perm %q: letters of rwxa", s)
	}
	return p, nil
}

func (r *Rule) addCalls(v string) error {
	for _, name := range strings.Split(v, ",") {
		if name == "all" {
			r.all = true
			r.nrs = calls{}
			continue
		}
		nr, ok := callNames[name]
		if !ok {
			n, err := strconv.ParseUint(name, 10, 64)
			if err != nil || n >= MaxSyscall {
				return errf("-S %s: not an x86-64 call", name)
			}
			nr = n
		}
		r.all = false
		r.nrs.set(nr)
	}
	return nil
}

func (r *Rule) addKey(k string) error {
	n := len(k)
	for _, o := range r.keys {
		n += len(o) + 1
	}
	if k == "" || n > maxKeyBytes {
		return errf("key %q: 1 to %d bytes in all", k, maxKeyBytes)
	}
	if len(r.keys) == 0 {
		r.conds = append(r.conds, cond{k: kKey})
	}
	r.keys = append(r.keys, k)
	return nil
}

// splitOp cuts "<name><op><value>".
func splitOp(s string) (string, op, string, error) {
	best, at := -1, -1
	for i, w := range opWords {
		if j := strings.Index(s, w.s); j > 0 && (at < 0 || j < at) {
			best, at = i, j
		}
	}
	if best < 0 || at+len(opWords[best].s) == len(s) {
		return "", 0, "", errf("%q: <field><op><value>", s)
	}
	return s[:at], opWords[best].op, s[at+len(opWords[best].s):], nil
}

func (r *Rule) check() error {
	if len(r.conds) > maxFields {
		return errf("more than %d fields", maxFields)
	}
	var hasPath, hasPerm bool
	for _, c := range r.conds {
		if (c.k == kPath || c.k == kDir) && hasPath {
			return errf("a rule takes one path or dir field")
		}
		hasPath = hasPath || c.k == kPath || c.k == kDir
		hasPerm = hasPerm || c.k == kPerm
	}
	if hasPerm && !hasPath {
		return errf("perm wants a path or dir field")
	}
	if r.Deny {
		return r.checkDeny()
	}
	return nil
}

// sortedCalls are the -S calls in number order, by name where known.
func (r *Rule) sortedCalls() []string {
	byNr := map[uint64]string{}
	for n, nr := range callNames {
		byNr[nr] = n
	}
	var nrs []uint64
	for nr := uint64(0); nr < MaxSyscall; nr++ {
		if r.nrs.has(nr) {
			nrs = append(nrs, nr)
		}
	}
	sort.Slice(nrs, func(i, j int) bool { return nrs[i] < nrs[j] })
	out := make([]string, len(nrs))
	for i, nr := range nrs {
		if n, ok := byNr[nr]; ok {
			out[i] = n
		} else {
			out[i] = strconv.FormatUint(nr, 10)
		}
	}
	return out
}
