package proc

// sysctlnet.go - /proc/sys/net's files (W41-S06), each opened through the
// caller's network namespace: procfs (procfs/net.go) only names them.
// ip_forward and the forwarding files switch the namespace's stack (every
// NIC, or the one named); the others are kept per namespace and read back,
// as Burrow's stack has nothing they change. A write needs root or
// CAP_NET_ADMIN, and its text must be a number. Never opens a conf/ file
// for an interface the namespace lacks. Docs: WAVE-41-oci-podman.md (S06).

import (
	"io/fs"
	"strconv"
	"strings"
	"syscall"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"burrow/kernel/procfs"
)

// sysctlFile is one open /proc/sys/net file.
type sysctlFile struct {
	ns   *netNS
	rest []string // below sys/net/
	r    *strings.Reader
}

// openSysctl opens name when it is one of /proc/sys/net's files.
func (p *Process) openSysctl(name string, flags int, ns *netNS) (int64, bool) {
	v, isV := p.files().(interface {
		FSPath(string) (fs.FS, string)
	})
	if !isV {
		return 0, false
	}
	f, inner := v.FSPath(name)
	parts := strings.Split(inner, "/")
	if _, isProc := f.(*procfs.FS); !isProc || len(parts) < 3 || parts[0] != "sys" || parts[1] != "net" {
		return 0, false
	}
	rest := parts[2:]
	def, iface, ok := procfs.NetSysctl(rest)
	if !ok {
		return 0, false
	}
	st := ns.stack()
	if iface != "" && iface != "all" && iface != "default" {
		if _, ok := nicNamed(st, iface, 0); !ok {
			return -int64(syscall.ENOENT), true
		}
	}
	if c := p.Cred(); flags&oAccMode != oRDONLY && c.UID[idFS] != 0 && !c.nsCapable(ns.owner, capNetAdmin) { // W41-S08
		return -int64(syscall.EACCES), true
	}
	h := &sysctlFile{ns: ns, rest: rest, r: strings.NewReader(ns.sysctlGet(rest, def) + "\n")}
	d := newFile(h, nil)
	d.setPath(name)
	d.flags = flags &^ (oCreat | oExcl | oTrunc | oCloexec)
	n, err := p.fds.add(d, 0, flags&oCloexec != 0)
	if err != nil {
		d.unref()
		return errno(err), true
	}
	return int64(n), true
}

func (h *sysctlFile) Read(b []byte) (int, error) { return h.r.Read(b) }
func (h *sysctlFile) Close() error               { return nil }
func (h *sysctlFile) Stat() (fs.FileInfo, error) { return anonInfo(h.rest[len(h.rest)-1]), nil }

// Write sets the value: a number, applied to the stack where it means one.
func (h *sysctlFile) Write(b []byte) (int, error) {
	text := strings.TrimSpace(string(b))
	if _, err := strconv.Atoi(text); err != nil {
		return 0, syscall.EINVAL
	}
	if err := h.ns.sysctlSet(h.rest, text); err != nil {
		return 0, err
	}
	return len(b), nil
}

// sysctlGet is the value at rest: the stack's forwarding, else the one
// kept, else def.
func (ns *netNS) sysctlGet(rest []string, def string) string {
	if proto, nic, ok := forwardingOf(ns.stack(), rest); ok {
		on := false
		for id := range ns.stack().NICInfo() {
			if nic == 0 || id == nic {
				f, _ := ns.stack().NICForwarding(id, proto)
				on = on || f
			}
		}
		if on {
			return "1"
		}
		return "0"
	}
	ns.mu.Lock()
	defer ns.mu.Unlock()
	if v, ok := ns.sysctl[strings.Join(rest, "/")]; ok {
		return v
	}
	return def
}

// sysctlSet keeps text at rest, switching forwarding where it is that.
func (ns *netNS) sysctlSet(rest []string, text string) error {
	st := ns.stack()
	if proto, nic, ok := forwardingOf(st, rest); ok {
		var err tcpip.Error
		if nic == 0 {
			err = st.SetForwardingDefaultAndAllNICs(proto, text != "0")
		} else {
			_, err = st.SetNICForwarding(nic, proto, text != "0")
		}
		if err != nil {
			return syscall.EINVAL
		}
		return nil
	}
	ns.mu.Lock()
	if ns.sysctl == nil {
		ns.sysctl = map[string]string{}
	}
	ns.sysctl[strings.Join(rest, "/")] = text
	ns.mu.Unlock()
	return nil
}

// forwardingOf says whether rest is a forwarding switch: its protocol and
// NIC (0: every NIC, for ip_forward and conf/all or conf/default).
func forwardingOf(st *stack.Stack, rest []string) (tcpip.NetworkProtocolNumber, tcpip.NICID, bool) {
	if len(rest) == 2 && rest[1] == "ip_forward" {
		return ipv4.ProtocolNumber, 0, true
	}
	if len(rest) != 4 || rest[3] != "forwarding" {
		return 0, 0, false
	}
	proto := tcpip.NetworkProtocolNumber(ipv4.ProtocolNumber)
	if rest[0] == "ipv6" {
		proto = ipv6.ProtocolNumber
	}
	if rest[2] == "all" || rest[2] == "default" {
		return proto, 0, true
	}
	nic, ok := nicNamed(st, rest[2], 0)
	return proto, nic, ok
}
