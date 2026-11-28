// filter.go - which calls are recorded (W37-S02): rules in auditctl's
// words, of which this slice knows "-a always,exit" with "-F pid=N" and
// "-S <number>" (S03 adds the rest of the language), and "-D" to delete
// them all. Wants is on every system call's path: with no rule it is one
// atomic load. A line it cannot honour is refused, never half-applied.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// MaxSyscall bounds call numbers in rules (Linux's x86-64 table ends below it).
const MaxSyscall = 512

type rule struct {
	pid   int                      // 0: any process
	calls *[MaxSyscall / 64]uint64 // nil: every call
}

func (r *rule) matches(pid int, nr uint64) bool {
	if r.pid != 0 && r.pid != pid {
		return false
	}
	return r.calls == nil || nr < MaxSyscall && r.calls[nr/64]>>(nr%64)&1 != 0
}

// Filter is safe for concurrent use.
type Filter struct {
	mu    sync.Mutex // writers
	on    atomic.Bool
	rules atomic.Pointer[[]rule]
}

// Wants says whether a call nr by process pid is recorded.
func (f *Filter) Wants(pid int, nr uint64) bool {
	if !f.on.Load() {
		return false
	}
	rs := *f.rules.Load()
	for i := range rs {
		if rs[i].matches(pid, nr) {
			return true
		}
	}
	return false
}

// Rules is how many rules are loaded.
func (f *Filter) Rules() int {
	if p := f.rules.Load(); p != nil {
		return len(*p)
	}
	return 0
}

// ErrRule is a line the filter cannot honour.
var ErrRule = errors.New("audit: rule not understood")

// Apply takes one control line.
func (f *Filter) Apply(line string) error {
	w := strings.Fields(line)
	if len(w) == 0 {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var old []rule
	if p := f.rules.Load(); p != nil {
		old = *p
	}
	switch {
	case len(w) == 1 && w[0] == "-D":
		f.set(nil)
		return nil
	case len(w) >= 2 && w[0] == "-a" && w[1] == "always,exit":
		r, err := parseRule(w[2:])
		if err != nil {
			return err
		}
		f.set(append(append([]rule(nil), old...), r))
		return nil
	}
	return fmt.Errorf("%w: %q", ErrRule, line)
}

func (f *Filter) set(rs []rule) {
	f.rules.Store(&rs)
	f.on.Store(len(rs) > 0)
}

func parseRule(w []string) (rule, error) {
	var r rule
	for i := 0; i < len(w); i += 2 {
		if i+1 >= len(w) {
			return r, fmt.Errorf("%w: %s wants a value", ErrRule, w[i])
		}
		switch k, v := w[i], w[i+1]; {
		case k == "-F" && strings.HasPrefix(v, "pid="):
			pid, err := strconv.Atoi(v[4:])
			if err != nil || pid <= 0 {
				return r, fmt.Errorf("%w: %s", ErrRule, v)
			}
			r.pid = pid
		case k == "-S":
			nr, err := strconv.ParseUint(v, 10, 64)
			if err != nil || nr >= MaxSyscall {
				return r, fmt.Errorf("%w: -S %s (a call's number)", ErrRule, v)
			}
			if r.calls == nil {
				r.calls = new([MaxSyscall / 64]uint64)
			}
			r.calls[nr/64] |= 1 << (nr % 64)
		default:
			return r, fmt.Errorf("%w: %s %s", ErrRule, k, v)
		}
	}
	return r, nil
}
