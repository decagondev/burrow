package proc

// procnet.go - /proc/net's files (W44-S04), each opened through the
// caller's network namespace: procfs (procfs/procnet.go) only names them.
// if_inet6 is one line per IPv6 address, as Linux's if6_seq_show writes
// it: the address in 32 hex digits, the interface's index, the prefix
// length, the scope (0x10 host, 0x20 link, 0x40 site, 0 global) and the
// flags (0x80, permanent: Burrow's addresses are set, never learned), then
// the name right-aligned in 8. Java lists its interfaces from it. Never
// writable, never another namespace's addresses.
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S04).

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"syscall"

	"burrow/kernel/procfs"
)

// procNetFile is one open /proc/net file: its text, made at open.
type procNetFile struct {
	name string
	r    *strings.Reader
}

func (h *procNetFile) Read(b []byte) (int, error) { return h.r.Read(b) }
func (h *procNetFile) Close() error               { return nil }
func (h *procNetFile) Stat() (fs.FileInfo, error) { return anonInfo(h.name), nil }

// openProcNet opens name when it is one of /proc/net's files.
func (p *Process) openProcNet(name string, flags int, ns *netNS) (int64, bool) {
	v, isV := p.files().(interface {
		FSPath(string) (fs.FS, string)
	})
	if !isV {
		return 0, false
	}
	f, inner := v.FSPath(name)
	parts := strings.Split(inner, "/")
	if _, isProc := f.(*procfs.FS); !isProc || len(parts) != 2 || parts[0] != "net" || !slices.Contains(procfs.ProcNetFiles, parts[1]) {
		return 0, false
	}
	if flags&oAccMode != oRDONLY {
		return -int64(syscall.EACCES), true
	}
	text := ""
	if st := ns.stack(); st != nil && parts[1] != "if_inet6" {
		text = procNetTable(st, parts[1]) // procnettab.go (W48-S05)
	} else if st != nil {
		var addrs []inet6Addr
		for id, info := range st.NICInfo() {
			for _, pa := range info.ProtocolAddresses {
				if a := pa.AddressWithPrefix; a.Address.Len() == 16 {
					addrs = append(addrs, inet6Addr{ip: a.Address.AsSlice(), index: int(id), prefix: a.PrefixLen, name: info.Name})
				}
			}
		}
		text = ifInet6(addrs)
	}
	h := &procNetFile{name: parts[1], r: strings.NewReader(text)}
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

// inet6Addr is one IPv6 address of an interface.
type inet6Addr struct {
	ip     []byte
	index  int
	prefix int
	name   string
}

// ifInet6 is if_inet6's text, by interface index, then address.
func ifInet6(addrs []inet6Addr) string {
	slices.SortFunc(addrs, func(a, b inet6Addr) int {
		if a.index != b.index {
			return a.index - b.index
		}
		return slices.Compare(a.ip, b.ip)
	})
	var b strings.Builder
	for _, a := range addrs {
		fmt.Fprintf(&b, "%032x %02x %02x %02x %02x %8s\n", a.ip, a.index, a.prefix, ipv6Scope(a.ip), 0x80, a.name)
	}
	return b.String()
}

// ipv6Scope is Linux's IFA scope of an address: host, link, site or global.
func ipv6Scope(ip []byte) int {
	switch {
	case slices.Equal(ip, []byte{15: 1}):
		return 0x10
	case ip[0] == 0xFE && ip[1]&0xC0 == 0x80:
		return 0x20
	case ip[0] == 0xFE && ip[1]&0xC0 == 0xC0:
		return 0x40
	}
	return 0
}
