package cgroup

// fs.go - the cgroup2 file system (W39-S04): a directory per group below
// a base (the tree's root, or a cgroup namespace's), each with the core
// files and those of the controllers its parent enables for it; mkdir
// makes a group and rmdir removes one. Files are generated when opened;
// Control applies a write of the limit files and subtree_control, and
// kernel/proc applies cgroup.procs, cgroup.threads, cgroup.kill and
// cgroup.freeze itself (they move and signal processes).
// Docs: docs/04-plan/waves/WAVE-39-jails.md.

import (
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
)

// FS is the cgroup2 file system from base.
type FS struct {
	Tree *Tree
	Base *Group
}

// files are the core files and each controller's.
var coreFiles = []string{"cgroup.controllers", "cgroup.events", "cgroup.freeze", "cgroup.kill", "cgroup.max.depth",
	"cgroup.max.descendants", "cgroup.procs", "cgroup.subtree_control", "cgroup.threads", "cgroup.type"}

var ctlFiles = map[int][]string{
	CPU:    {"cpu.max", "cpu.stat", "cpu.weight", "cpu.weight.nice"},
	Memory: {"memory.current", "memory.events", "memory.high", "memory.max", "memory.oom.group", "memory.peak", "memory.stat"},
	Pids:   {"pids.current", "pids.events", "pids.max"},
}

// Files are g's files, sorted.
func (g *Group) Files() []string {
	out := append([]string(nil), coreFiles...)
	if g.parent != nil {
		c := g.Stats().Controllers
		for _, n := range names {
			if c&n.bit != 0 {
				out = append(out, ctlFiles[n.bit]...)
			}
		}
	} else {
		out = append(out, "cpu.stat", "memory.stat")
	}
	return out
}

// Resolve is the group and file (or "" for a directory) at an io/fs path.
func (f FS) Resolve(name string) (*Group, string, bool) {
	if name == "." {
		return f.Base, "", true
	}
	dir, file := name, ""
	if i := strings.LastIndex(name, "/"); i >= 0 {
		dir, file = name[:i], name[i+1:]
	} else {
		dir, file = ".", name
	}
	if g, ok := f.Tree.Lookup(f.Base, name); ok {
		return g, "", true
	}
	g, ok := f.Tree.Lookup(f.Base, dir)
	if !ok {
		return nil, "", false
	}
	for _, n := range g.Files() {
		if n == file {
			return g, file, true
		}
	}
	return nil, "", false
}

// Open implements fs.FS.
func (f FS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	g, file, ok := f.Resolve(name)
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	if file == "" {
		return &dir{f: f, g: g, name: baseName(name)}, nil
	}
	return &content{name: file, g: g, r: strings.NewReader(f.Content(g, file))}, nil
}

// Mkdir makes a group (W39-S04: the Writable face the VFS asks).
func (f FS) Mkdir(name string, _ fs.FileMode, _ time.Time) error {
	parent, base := ".", name
	if i := strings.LastIndex(name, "/"); i >= 0 {
		parent, base = name[:i], name[i+1:]
	}
	g, ok := f.Tree.Lookup(f.Base, parent)
	if !ok {
		return fs.ErrNotExist
	}
	_, err := f.Tree.Mkdir(g, base)
	return err
}

// Remove removes an empty group; files cannot be removed.
func (f FS) Remove(name string) error {
	g, file, ok := f.Resolve(name)
	switch {
	case !ok:
		return fs.ErrNotExist
	case file != "" || g == f.Base:
		return syscall.EPERM
	}
	return f.Tree.Rmdir(g)
}

// WriteFile is refused: kernel/proc writes the files through Control.
func (f FS) WriteFile(string, []byte, fs.FileMode, time.Time) error { return syscall.EINVAL }

// Content is a file's text now.
func (f FS) Content(g *Group, file string) string {
	if f.Tree.OnMem != nil && strings.HasPrefix(file, "memory.") {
		f.Tree.OnMem(g, false)
	}
	s := g.Stats()
	switch file {
	case "cgroup.controllers":
		return ctlList(s.Controllers)
	case "cgroup.subtree_control":
		return ctlList(s.Subtree)
	case "cgroup.events":
		return fmt.Sprintf("populated %d\nfrozen %d\n", b2i(s.Populated), b2i(s.Frozen))
	case "cgroup.freeze":
		return fmt.Sprintf("%d\n", b2i(s.Frozen))
	case "cgroup.type":
		return "domain\n"
	case "cgroup.max.depth", "cgroup.max.descendants":
		return "max\n"
	case "pids.max":
		return limit(s.PidsMax)
	case "pids.current":
		return fmt.Sprintf("%d\n", s.Pids)
	case "pids.events":
		return fmt.Sprintf("max %d\n", s.PidsEvents)
	case "memory.max":
		return limit(s.MemMax)
	case "memory.high":
		return limit(s.MemHigh)
	case "memory.current":
		return fmt.Sprintf("%d\n", s.Mem)
	case "memory.peak":
		return fmt.Sprintf("%d\n", s.MemPeak)
	case "memory.events":
		return fmt.Sprintf("low 0\nhigh %d\nmax %d\noom %d\noom_kill %d\noom_group_kill 0\n", s.Events.High, s.Events.Max, s.Events.OOM, s.Events.OOMKill)
	case "memory.stat":
		return fmt.Sprintf("anon %d\nfile 0\nkernel 0\nshmem 0\n", s.Mem)
	case "memory.oom.group":
		return "0\n"
	case "cpu.stat":
		return cpuStat(g)
	}
	return cpuContent(s, file)
}

// Control applies a write to a limit file or cgroup.subtree_control;
// handled is false for the files kernel/proc applies itself.
func (f FS) Control(g *Group, file, text string) (handled bool, err error) {
	v := strings.TrimSpace(text)
	switch file {
	case "cgroup.subtree_control":
		return true, f.Tree.SetSubtree(g, v)
	case "pids.max":
		n, err := parseLimit(v, false)
		if err == nil {
			f.Tree.SetPidsMax(g, n)
		}
		return true, err
	case "memory.max", "memory.high":
		n, err := parseLimit(v, true)
		if err == nil && file == "memory.max" {
			f.Tree.SetMemMax(g, n)
		} else if err == nil {
			f.Tree.SetMemHigh(g, n)
		}
		if err == nil && f.Tree.OnMem != nil {
			f.Tree.OnMem(g, true)
		}
		return true, err
	case "memory.oom.group":
		return true, nil
	case "cgroup.procs", "cgroup.threads", "cgroup.kill", "cgroup.freeze":
		return false, nil
	}
	return f.cpuControl(g, file, v)
}

// parseLimit reads "max" or a number (with a K, M or G suffix for bytes).
func parseLimit(v string, bytes bool) (int64, error) {
	if v == "max" {
		return Max, nil
	}
	mul := int64(1)
	if bytes && v != "" {
		switch v[len(v)-1] {
		case 'k', 'K':
			mul = 1 << 10
		case 'm', 'M':
			mul = 1 << 20
		case 'g', 'G':
			mul = 1 << 30
		}
		if mul != 1 {
			v = v[:len(v)-1]
		}
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, syscall.EINVAL
	}
	return n * mul, nil
}

func limit(v int64) string {
	if v == Max {
		return "max\n"
	}
	return fmt.Sprintf("%d\n", v)
}

func ctlList(bits int) string {
	var w []string
	for _, n := range names {
		if bits&n.bit != 0 {
			w = append(w, n.name)
		}
	}
	return strings.Join(w, " ") + "\n"
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func baseName(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

// Attr is what stat says of a group's directory or file.
func attr(id int, file string) fsattr.Attr {
	return fsattr.Attr{Ino: uint64(id)<<8 | uint64(len(file)), Nlink: 1}
}
