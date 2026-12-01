package proc

// xattrcalls.go - listxattr and the twelve extended-attribute calls'
// entries (W41-S02): the path forms follow a final link, the l forms do
// not, the f forms take a descriptor. Docs: xattr.go.

import (
	"strings"
	"syscall"
)

// listXattr answers listxattr for name: the names each ending in a NUL,
// "trusted." ones only for CAP_SYS_ADMIN; empty where nothing keeps them.
func (p *Process) listXattr(name string, listVA, size uint64) int64 {
	x, ok := p.xattrs()
	if name == "" || !ok {
		return 0
	}
	names, err := x.Xattrs(name)
	if errno(err) == -int64(syscall.EOPNOTSUPP) {
		return 0
	}
	if err != nil {
		return errno(err)
	}
	c := p.Cred()
	var buf []byte
	for _, n := range names {
		if strings.HasPrefix(n, "trusted.") && !c.capable(capSysAdmin) {
			continue
		}
		buf = append(append(buf, n...), 0)
	}
	switch {
	case size == 0:
		return int64(len(buf))
	case uint64(len(buf)) > size:
		return -int64(syscall.ERANGE)
	}
	if err := p.mem.CopyOut(listVA, buf); err != nil {
		return -int64(syscall.EFAULT)
	}
	return int64(len(buf))
}

// xattrCall is one of the twelve: op on the file arg 0 names.
func xattrCall(byFD, follow bool, op func(p *Process, name string, a [6]uint64) int64) handler {
	return func(p *Process, a [6]uint64) (int64, bool) {
		name, e := p.xattrTarget(a[0], byFD, follow)
		if e != 0 {
			return ok(e)
		}
		return ok(op(p, name, a))
	}
}

func init() {
	get := func(p *Process, name string, a [6]uint64) int64 { return p.getXattr(name, a[1], a[2], a[3]) }
	set := func(p *Process, name string, a [6]uint64) int64 { return p.setXattr(name, a[1], a[2], a[3], a[4]) }
	list := func(p *Process, name string, a [6]uint64) int64 { return p.listXattr(name, a[1], a[2]) }
	remove := func(p *Process, name string, a [6]uint64) int64 { return p.removeXattr(name, a[1]) }
	for nr, h := range map[uint64]handler{
		188: xattrCall(false, true, set), 189: xattrCall(false, false, set), 190: xattrCall(true, false, set),
		191: xattrCall(false, true, get), 192: xattrCall(false, false, get), 193: xattrCall(true, false, get),
		194: xattrCall(false, true, list), 195: xattrCall(false, false, list), 196: xattrCall(true, false, list),
		197: xattrCall(false, true, remove), 198: xattrCall(false, false, remove), 199: xattrCall(true, false, remove),
	} {
		table[nr] = h
	}
}
