package proc

// threadnet.go - a thread's own network namespace (W41-S07): on Linux every
// namespace is a thread's, and Go programs lean on that for the network:
// podman's netns package unshares CLONE_NEWNET on a locked thread, binds
// /proc/thread-self/ns/net to /run/netns/<name> and lets the thread die,
// so the rest of podman never leaves the host's namespace. Burrow keeps
// namespaces per process (jail.go); a thread of a process with more than
// one may have a network namespace of its own instead, set by unshare or
// setns of the network alone, read when it makes a socket, opens
// /proc/sys/net or forks, made its process's by execve, and given up
// when it ends. A process's only thread still changes the process's.
// Docs: WAVE-41-oci-podman.md (S07).

import "sync/atomic"

// threadNet is the part of a Thread this file keeps.
type threadNet struct {
	net atomic.Pointer[netNS] // nil: its process's
}

// netNS is t's network namespace.
func (t *Thread) netNS() *netNS {
	if n := t.net.Load(); n != nil {
		return n
	}
	return t.p.netNS()
}

// setNet makes n t's own network namespace (nil: its process's again),
// counting t in it instead of the one it had.
func (t *Thread) setNet(n *netNS) {
	if n == t.p.netNS() {
		n = nil
	}
	if n != nil {
		n.enter()
	}
	if old := t.net.Swap(n); old != nil {
		old.leave()
	}
}

// ownNet says whether a change of the network namespace alone (flags)
// by t is t's own: t is not its process's only thread.
func (t *Thread) ownNet(flags uint64) bool {
	if flags&cloneNewAll != cloneNewNet {
		return false
	}
	t.p.mu.Lock()
	defer t.p.mu.Unlock()
	return len(t.p.threads) > 1
}

// dropThreadNets gives up the own namespaces of threads ts, which their
// process has already taken out of its table (exit, execve's endOthers).
func dropThreadNets(ts []*Thread) {
	for _, t := range ts {
		if old := t.net.Swap(nil); old != nil {
			old.leave()
		}
	}
}

// threadJail is j with t's own network namespace, if it has one.
func (t *Thread) threadJail(j *Jail) *Jail {
	n := t.net.Load()
	if n == nil {
		return j
	}
	c := *j
	c.net = n
	return &c
}

// threadOf is p's thread tid, nil for none.
func (p *Process) threadOf(tid int) *Thread {
	if tid <= 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.threads[tid]
}

// leaderNet is the network namespace of p's leader thread (tid = pid),
// which /proc/<pid>/ns/net shows, as Linux's; its process's without one.
func (p *Process) leaderNet() *netNS {
	if t := p.threadOf(p.PID); t != nil {
		return t.netNS()
	}
	return p.netNS()
}

// netToProcess makes t's own network namespace its process's (execve: the
// other threads are gone, and Linux's thread keeps its namespaces).
func (t *Thread) netToProcess() {
	n := t.net.Swap(nil)
	if n == nil {
		return
	}
	p := t.p
	old := p.netNS()
	j := *p.jail()
	j.net = n
	p.jailPtr.Store(&j)
	p.moveNet(old)
	n.leave() // the thread's count; the process's is moveNet's
}
