package proc

// netns.go - network namespaces (W39-S06): a jail's network part is a
// stack of its own (kernel/netstack, lo alone at first) or, for the first
// namespace, the kernel's (eth0..). Sockets, rtnetlink, the interface
// ioctls and /proc/<pid>/ns/net use the caller's. veth ends attached to a
// namespace are kept with it, so a move takes an end from one stack to
// another and the namespace's end deletes them (both ends, as Linux). A
// namespace lives while a process is in it; the last one out closes its
// stack (PIT-165). Docs: docs/04-plan/waves/WAVE-39-jails.md (S06).

import (
	"sync"

	"burrow/kernel/netstack"

	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

type netNS struct {
	id    uint64
	sys   *System
	own   *netstack.Stack // nil for the first namespace: the kernel's stack
	mu    sync.Mutex
	refs  int
	owner *userNS                      // W41-S08: nil is the initial user namespace
	veths map[string]*netstack.VethEnd // ends attached here, by name
	// W39-S07: its bridges by name, and its NAT (natcall.go)
	bridges map[string]*netstack.Bridge
	nat     netstack.NAT
	sysctl  map[string]string     // W41-S06: /proc/sys/net's kept values (sysctlnet.go)
	subs    map[*netlinkSock]bool // W42-S02: rtnetlink sockets in a group (rtnlnotify.go)
}

// stack is ns's network stack (nil before the kernel's started).
func (ns *netNS) stack() *stack.Stack {
	if ns.own != nil {
		return ns.own.Stack
	}
	return ns.sys.network()
}

// rootNet is the first network namespace.
func (s *System) rootNet() *netNS {
	s.netOnce.Do(func() { s.firstNet = &netNS{id: nsFirst("net"), sys: s, veths: map[string]*netstack.VethEnd{}} })
	return s.firstNet
}

// netNS is p's network namespace.
func (p *Process) netNS() *netNS {
	if n := p.jail().net; n != nil {
		return n
	}
	return p.sys.rootNet()
}

// network is the stack p's sockets are made on.
func (p *Process) network() *stack.Stack { return p.netNS().stack() }

// newNetNS is a namespace with lo alone.
func (s *System) newNetNS() (*netNS, error) {
	st, err := netstack.NewLoopback()
	if err != nil {
		return nil, err
	}
	return &netNS{id: lastNS.Add(1), sys: s, own: st, veths: map[string]*netstack.VethEnd{}}, nil
}

func (ns *netNS) enter() {
	ns.mu.Lock()
	ns.refs++
	ns.mu.Unlock()
}

// leave drops a process; the last one out of a namespace of its own ends
// it: its veth pairs deleted, its stack closed.
func (ns *netNS) leave() {
	ns.mu.Lock()
	ns.refs--
	last := ns.refs <= 0 && ns.own != nil
	var ends []*netstack.VethEnd
	if last {
		for _, e := range ns.veths {
			ends = append(ends, e)
		}
		ns.veths = map[string]*netstack.VethEnd{}
	}
	ns.mu.Unlock()
	if !last {
		return
	}
	for _, b := range ns.bridges {
		b.Delete()
	}
	for _, e := range ends {
		ns.sys.dropVeth(e.Peer())
		e.Delete()
	}
	ns.own.Close()
}

// dropVeth forgets end e wherever it is kept (its pair is going).
func (s *System) dropVeth(e *netstack.VethEnd) {
	s.vethHome.Lock()
	home := s.vethHomes[e]
	delete(s.vethHomes, e)
	s.vethHome.Unlock()
	if home != nil {
		home.mu.Lock()
		if home.veths[e.Name] == e {
			delete(home.veths, e.Name)
		}
		home.mu.Unlock()
	}
}

// keepVeth records e as attached in ns.
func (s *System) keepVeth(ns *netNS, e *netstack.VethEnd) {
	ns.mu.Lock()
	ns.veths[e.Name] = e
	ns.mu.Unlock()
	s.vethHome.Lock()
	if s.vethHomes == nil {
		s.vethHomes = map[*netstack.VethEnd]*netNS{}
	}
	s.vethHomes[e] = ns
	s.vethHome.Unlock()
}
