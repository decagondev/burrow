// filter.go - which calls are recorded (W37-S02, S03) or refused (S06):
// the exit rules in order, the first that matches a finished call
// deciding (always records, never does not), as Linux's exit list; the
// deny rules in order before the call, the first that matches refusing it. MayWant is on every system
// call's path: with no rule, or audit off (-e 0), one atomic load; else a
// bit in the union of what the always rules can match. Control takes
// auditctl's lines: -a/-A/-w add, -d/-W delete, -D deletes all, -e 0|1|2
// (2 locks the rules until restart, even for root), -l lists. A line it
// cannot honour is refused whole, never half-applied.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
)

const maxRules = 1024

// Errors of Control; dev.go turns them into errnos.
var (
	ErrRule   = errors.New("audit: rule not understood")  // EINVAL
	ErrLocked = errors.New("audit: rules locked by -e 2") // EPERM
	ErrExists = errors.New("audit: rule exists")          // EEXIST
	ErrPerm   = errors.New("audit: not permitted")        // EPERM: a capability missing (W38-S01)
	ErrNoRule = errors.New("audit: no such rule")         // ENOENT
)

type filterState struct {
	rules []*Rule
	may   calls // what an always or deny rule can match
	deny  calls // what a deny rule can match
	paths calls // calls a path rule can match: their paths are resolved first
}

// Filter is safe for concurrent use.
type Filter struct {
	// Resolve, if set, turns a rule's path into the tree's (links
	// followed) and says whether it is a directory.
	Resolve func(path string) (string, bool)
	// Changed, if set, is called after the rules or -e changed (W55-S03).
	Changed func()

	mu     sync.Mutex // writers
	off    bool       // -e 0
	locked bool       // -e 2: on, and no change until restart
	on     atomic.Bool
	state  atomic.Pointer[filterState]
}

func (f *Filter) load() *filterState {
	if s := f.state.Load(); s != nil {
		return s
	}
	return &filterState{}
}

// MayWant says whether a call nr may be recorded (Decide says after it).
func (f *Filter) MayWant(nr uint64) bool {
	return f.on.Load() && f.load().may.has(nr)
}

// NeedsPaths says whether a rule wants call nr's paths resolved.
func (f *Filter) NeedsPaths(nr uint64) bool { return f.load().paths.has(nr) }

// Decide says whether c is recorded, and with which keys.
func (f *Filter) Decide(c *Call) (bool, []string) {
	for _, r := range f.load().rules {
		if !r.Deny && r.match(c) {
			return !r.Never, r.keys
		}
	}
	return false, nil
}

// Rules is how many rules are loaded.
func (f *Filter) Rules() int { return len(f.load().rules) }

// Apply takes one control line that changes the rules.
func (f *Filter) Apply(line string) error {
	_, err := f.Control(line)
	return err
}

// Control takes one line; a query's answer is its reply.
func (f *Filter) Control(line string) (string, error) {
	w := strings.Fields(line)
	if len(w) == 0 {
		return "", nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if w[0] == "-l" && len(w) == 1 {
		return f.list(), nil
	}
	if f.locked {
		return "", fmt.Errorf("%w: %s", ErrLocked, w[0])
	}
	old := f.load().rules
	switch {
	case w[0] == "-D" && len(w) == 1:
		f.set(nil)
	case w[0] == "-e" && len(w) == 2 && len(w[1]) == 1 && w[1][0] >= '0' && w[1][0] <= '2':
		f.off, f.locked = w[1] == "0", w[1] == "2"
		f.set(old)
	case w[0] == "-a" || w[0] == "-A" || w[0] == "-w":
		r, err := f.parse(w)
		if err != nil {
			return "", err
		}
		if find(old, r) >= 0 {
			return "", fmt.Errorf("%w: %s", ErrExists, r)
		}
		if len(old) >= maxRules {
			return "", fmt.Errorf("%w: more than %d rules", ErrRule, maxRules)
		}
		if w[0] == "-A" {
			f.set(append([]*Rule{r}, old...))
		} else {
			f.set(append(append([]*Rule(nil), old...), r))
		}
	case w[0] == "-d" || w[0] == "-W":
		head := "-a"
		if w[0] == "-W" {
			head = "-w"
		}
		r, err := f.parse(append([]string{head}, w[1:]...))
		if err != nil {
			return "", err
		}
		i := find(old, r)
		if i < 0 {
			return "", fmt.Errorf("%w: %s", ErrNoRule, r)
		}
		f.set(append(append([]*Rule(nil), old[:i]...), old[i+1:]...))
	default:
		return "", fmt.Errorf("%w: %q", ErrRule, line)
	}
	return "", nil
}

// parse reads a rule and resolves its path.
func (f *Filter) parse(w []string) (*Rule, error) {
	r, err := parseRule(w)
	if err != nil {
		return nil, err
	}
	for i, c := range r.conds {
		if c.k != kPath && c.k != kDir {
			continue
		}
		r.target = c.s
		if f.Resolve != nil {
			t, dir := f.Resolve(c.s)
			r.target = t
			if r.watch && dir {
				r.conds[i].k = kDir
			}
		}
	}
	return r, nil
}

func find(rs []*Rule, r *Rule) int {
	s := r.String()
	for i, o := range rs {
		if o.String() == s {
			return i
		}
	}
	return -1
}

func (f *Filter) set(rs []*Rule) {
	s := &filterState{rules: rs}
	for _, r := range rs {
		m := r.mayMatch()
		if !r.Never {
			s.may.or(&m)
		}
		if r.Deny {
			s.deny.or(&m)
		}
		if r.needsPaths() {
			s.paths.or(&m)
		}
	}
	f.state.Store(s)
	f.on.Store(!f.off && len(rs) > 0)
	if f.Changed != nil {
		f.Changed()
	}
}

// Enabled is -e's state: 0, 1 or 2.
func (f *Filter) Enabled() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case f.off:
		return 0
	case f.locked:
		return 2
	}
	return 1
}

func (f *Filter) list() string {
	rs := f.load().rules
	if len(rs) == 0 {
		return "No rules\n"
	}
	var b strings.Builder
	for _, r := range rs {
		b.WriteString(r.String() + "\n")
	}
	return b.String()
}
