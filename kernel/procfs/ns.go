package procfs

// ns.go - /proc/<pid>/ns (W39-S02): a link per namespace part the process
// has, reading as Linux's "uts:[4026531838]" for a caller allowed to trace
// it; kernel/proc opens one as a descriptor setns takes (the target is no
// path, so the walker never follows it). Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"io/fs"
	"strconv"

	"burrow/kernel/fsattr"
)

// NS is one namespace part: its kind ("mnt", "uts", "ipc") and number.
type NS struct {
	Kind string
	ID   uint64
}

const inoNS = 1 << 60 // ns/ inodes: pid above this, the kind's index below

// nsNode is ns/ or one link in it.
func (f *FS) nsNode(p *Proc, a fsattr.Attr, rest []string) (node, error) {
	a.Ino = inoNS | uint64(p.PID)<<8
	if len(rest) == 0 {
		d := f.dir("ns", a, func() []string {
			names := make([]string, len(p.NS))
			for i, n := range p.NS {
				names[i] = n.Kind
			}
			return names
		})
		d.mode = fs.ModeDir | 0o511
		return d, nil
	}
	for i, n := range p.NS {
		if len(rest) == 1 && n.Kind == rest[0] {
			a.Ino += uint64(i + 1)
			return f.link(n.Kind, a, 0o777, f.guarded(p.PID, n.Kind+":["+strconv.FormatUint(n.ID, 10)+"]")), nil
		}
	}
	return node{}, fs.ErrNotExist
}

// mountsOf is p's mount table: its namespace's (W39-S02), else the system's.
func (f *FS) mountsOf(p *Proc) []Mount {
	if p.Mounts != nil {
		return p.Mounts
	}
	return f.src.Mounts()
}
