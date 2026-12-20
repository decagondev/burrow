package proc

// idmap.go - /proc/<pid>/uid_map, gid_map and setgroups written (W41-S08,
// Linux's kernel/user_namespace.c map_write and proc_setgroups_write): a
// map is written once, in one write, by its namespace's processes or its
// parent's, with CAP_SYS_ADMIN in it; its lower ids are named in the parent
// namespace and must map there. A process may map only itself (its
// namespace's owner, one line of one id: its euid, or its egid once
// setgroups is "deny") unless it and the opener hold CAP_SETUID or
// CAP_SETGID in the parent. setgroups takes "deny" until the gid map is
// written and never "allow" again. Reads are procfs's (procsource.go).
// Never changes a map once written. Docs: WAVE-41-oci-podman.md (S08).

import (
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"syscall"
)

// openIDMap opens proc/<pid>/uid_map, gid_map or setgroups for writing:
// its owner or CAP_DAC_OVERRIDE, as the file's mode 0644 asks.
func (p *Process) openIDMap(name string) (fs.File, int64, bool) {
	parts := p.procParts(name) // BUG-0229: wherever its /proc is mounted
	if len(parts) != 3 || parts[0] != "proc" || (parts[2] != "uid_map" && parts[2] != "gid_map" && parts[2] != "setgroups") {
		return nil, 0, false
	}
	pid, err := strconv.Atoi(parts[1])
	if err != nil {
		return nil, -int64(syscall.ENOENT), true
	}
	s := p.sys
	s.mu.Lock()
	q := s.byPID[p.procPID(name, pid)]
	s.mu.Unlock()
	if q == nil {
		return nil, -int64(syscall.ENOENT), true
	}
	c, qc := p.Cred(), q.Cred()
	if c.UID[idFS] != qc.UID[idEff] && !c.capable(capDACOverride) {
		return nil, -int64(syscall.EACCES), true
	}
	return &idMapFile{opener: c, writer: p, ns: qc.userNS(), kind: parts[2]}, 0, true
}

// idMapFile is an open map or setgroups file.
type idMapFile struct {
	opener Cred     // the opener's credentials, as Linux's file->f_cred
	writer *Process // who writes it
	ns     *userNS
	kind   string
}

func (f *idMapFile) Read([]byte) (int, error)   { return 0, io.EOF }
func (f *idMapFile) Close() error               { return nil }
func (f *idMapFile) Stat() (fs.FileInfo, error) { return anonInfo(f.kind), nil }

func (f *idMapFile) Write(b []byte) (int, error) {
	ns := f.ns
	on := f.opener.userNS()
	if ns == initUserNS || on != ns && on != ns.parent {
		return 0, syscall.EPERM
	}
	if f.kind == "setgroups" {
		if err := ns.setSetgroups(strings.TrimSpace(string(b))); err != nil {
			return 0, err
		}
		return len(b), nil
	}
	group := f.kind == "gid_map"
	ext, err := parseIDMap(string(b))
	if err != nil {
		return 0, err
	}
	for i := range ext { // the lower ids are the parent's names
		k, ok := ns.parent.toKernelRange(ext[i].lower, ext[i].count, group)
		if !ok {
			return 0, syscall.EPERM
		}
		ext[i].lower = k
	}
	if !f.opener.nsCapable(ns, capSysAdmin) || !f.permitted(ext, group) {
		return 0, syscall.EPERM
	}
	ns.mu.Lock()
	defer ns.mu.Unlock()
	if group && ns.gidSet || !group && ns.uidSet {
		return 0, syscall.EPERM
	}
	if group {
		ns.gids, ns.gidSet = ext, true
	} else {
		ns.uids, ns.uidSet = ext, true
	}
	return len(b), nil
}

// permitted is new_idmap_permitted: the owner mapping only itself, or
// CAP_SETUID (CAP_SETGID) in the parent for both writer and opener.
func (f *idMapFile) permitted(ext []idExtent, group bool) bool {
	ns, o := f.ns, &f.opener
	if len(ext) == 1 && ext[0].count == 1 && ns.owner == o.UID[idEff] {
		ns.mu.Lock()
		deny := ns.denySetgroups
		ns.mu.Unlock()
		switch {
		case !group && ext[0].lower == o.UID[idEff]:
			return true
		case group && deny && ext[0].lower == o.GID[idEff]:
			return true
		}
	}
	cap := capSetuid
	if group {
		cap = capSetgid
	}
	w := f.writer.Cred()
	return o.nsCapable(ns.parent, cap) && w.nsCapable(ns.parent, cap)
}

// setSetgroups is a write of "allow" or "deny".
func (ns *userNS) setSetgroups(v string) error {
	ns.mu.Lock()
	defer ns.mu.Unlock()
	switch {
	case v == "allow" && ns.denySetgroups:
		return syscall.EPERM // never again once denied
	case v == "allow":
	case v == "deny" && ns.gidSet:
		return syscall.EPERM // the gid map was written with setgroups allowed
	case v == "deny":
		ns.denySetgroups = true
	default:
		return syscall.EINVAL
	}
	return nil
}

// parseIDMap reads a map's lines "first lower count": at most 340, no
// empty or wrapping range, no overlap among the firsts or the lowers.
func parseIDMap(text string) ([]idExtent, error) {
	var out []idExtent
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			return nil, syscall.EINVAL
		}
		var v [3]uint32
		for i, s := range f {
			n, err := strconv.ParseUint(s, 10, 32)
			if err != nil {
				return nil, syscall.EINVAL
			}
			v[i] = uint32(n)
		}
		e := idExtent{first: v[0], lower: v[1], count: v[2]}
		if e.count == 0 || e.first+e.count <= e.first || e.lower+e.count <= e.lower {
			return nil, syscall.EINVAL
		}
		for _, o := range out {
			if overlap(e.first, e.count, o.first, o.count) || overlap(e.lower, e.count, o.lower, o.count) {
				return nil, syscall.EINVAL
			}
		}
		out = append(out, e)
	}
	if len(out) == 0 || len(out) > maxExtents {
		return nil, syscall.EINVAL
	}
	return out, nil
}

func overlap(a, an, b, bn uint32) bool { return a < b+bn && b < a+an }

// toKernelRange is the kernel's first id for count ids from id in ns, all
// within one line of its map; false when they are not.
func (ns *userNS) toKernelRange(id, count uint32, group bool) (uint32, bool) {
	if ns == nil || ns == initUserNS {
		return id, id+count-1 >= id
	}
	for _, e := range ns.extents(group) {
		if id >= e.first && id-e.first < e.count && count <= e.count-(id-e.first) {
			return e.lower + (id - e.first), true
		}
	}
	return 0, false
}

// mapText is a map as /proc/<pid>/uid_map shows it: each line's lower ids
// named in the parent namespace ("" for the initial namespace).
func (ns *userNS) mapText(group bool) string {
	if ns == nil || ns == initUserNS {
		return ""
	}
	var b strings.Builder
	for _, e := range ns.extents(group) {
		fmt.Fprintf(&b, "%10d %10d %10d\n", e.first, ns.parent.fromKernel(e.lower, group), e.count)
	}
	return b.String()
}

// setgroupsText is /proc/<pid>/setgroups.
func (ns *userNS) setgroupsText() string {
	if ns == nil || ns == initUserNS {
		return ""
	}
	ns.mu.Lock()
	defer ns.mu.Unlock()
	if ns.denySetgroups {
		return "deny\n"
	}
	return "allow\n"
}
