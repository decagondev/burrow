// deny.go - deny rules (W37-S06), Burrow's own action beside Linux's
// always and never: "-a always,deny -S <calls> -F ..." refuses a matching
// call with EACCES before it runs, and the call is always recorded with
// "action": "deny" (kernel/proc/audit.go). A deny rule names its calls,
// never a result (it is decided before there is one), and never a call a
// thread must be able to make: ending, or returning from a signal
// handler. Deny rules are kept in the same list and are listed, deleted
// and locked (-e 2) like the others; -e 0 turns them off with the rest.
// Never refuses a call by itself: Filter.Denied answers, kernel/proc acts.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

// undeniable are calls a deny rule may not name.
var undeniable = []string{"rt_sigreturn", "exit", "exit_group", "restart_syscall"}

// checkDeny: a deny rule names its calls and looks at no result.
func (r *Rule) checkDeny() error {
	if r.all {
		return errf("always,deny wants -S calls, not all")
	}
	for _, n := range undeniable {
		if r.nrs.has(callNames[n]) {
			return errf("always,deny: %s cannot be refused", n)
		}
	}
	for _, c := range r.conds {
		if c.k == kExit || c.k == kSuccess {
			return errf("always,deny is decided before the call: no %s field", c.k)
		}
	}
	return nil
}

// Denied says, before the call runs, whether a deny rule refuses c (its
// subject, arguments and paths; no result yet), and with which keys.
func (f *Filter) Denied(c *Call) (bool, []string) {
	s := f.load()
	if !s.deny.has(c.NR) {
		return false, nil
	}
	for _, r := range s.rules {
		if r.Deny && r.match(c) {
			return true, r.keys
		}
	}
	return false, nil
}
