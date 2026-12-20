package proc

// pivotpaths.go - open paths after pivot_root and a detaching umount2
// (BUG-0229). Burrow keeps a description's place and a cwd as paths where
// Linux keeps the dentry, so both calls must move them as the tree moves:
// after pivot_root what lay below the new root is named from "/" and the
// rest of the old tree from below put_old (a cwd at the old root goes to
// the new one, as Linux moves it); after umount2(MNT_DETACH) what lay in
// the detached mounts is named below the hidden name the VFS keeps them at
// (kernel/vfs/detach.go). bubblewrap opens /proc, pivots, detaches the old
// root, pivots again and only then reads /proc/self through that
// descriptor. Never moves a path in a detached tree on a pivot, nor any on
// a detach of the namespace's "." (every path is below it).
// Docs: BUGS_AND_MITIGATIONS.md (BUG-0229), WAVE-52-alpine-containers.md (S04).

import (
	"strings"

	"burrow/kernel/vfs"
)

// pivotedName is name after pivot_root(newRoot, putOld) (both link-free
// io/fs paths, putOld at or below newRoot), and whether it moved. Names
// may start with "/" (a cwd) or not (a description's io/fs path).
func pivotedName(name, newRoot, putOld string) (string, bool) {
	slash := strings.HasPrefix(name, "/")
	bare := vfs.Clean(name)
	var out string
	switch {
	case vfs.Detached(bare), slash && bare == ".":
		return name, false // a detached tree stays; a cwd at the old root moves to the new
	case bare == newRoot:
		out = "."
	case strings.HasPrefix(bare, newRoot+"/"):
		out = bare[len(newRoot)+1:]
	default: // the old tree, now below putOld
		old := strings.TrimPrefix(strings.TrimPrefix(putOld, newRoot), "/")
		switch {
		case old == "":
			out = bare
		case bare == ".":
			out = old
		default:
			out = old + "/" + bare
		}
	}
	if slash {
		out = "/" + strings.TrimPrefix(out, ".")
	}
	return out, out != name
}

// detacher is the VFS's Detach (BUG-0229).
type detacher interface {
	Detach(point string) (string, error)
}

// procParts is name's elements as /proc's write handlers (idmap.go,
// comm.go, ...) read them: "proc", then the path inside the procfs mount
// name lies in, wherever it is mounted. bubblewrap writes its uid map
// through a descriptor of a /proc whose old root it detached (BUG-0229);
// the handlers took only a path that starts "proc/".
func (p *Process) procParts(name string) []string {
	if w, ok := p.files().(interface{ Within(string) (string, string) }); ok {
		if kind, rel := w.Within(name); kind == "proc" {
			if rel == "." {
				return []string{"proc"}
			}
			return append([]string{"proc"}, strings.Split(rel, "/")...)
		}
	}
	return strings.Split(name, "/")
}
