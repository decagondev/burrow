package procfs

// task.go - /proc/<pid>/task/ (W23-S02): a directory per thread with its
// own stat, status and comm, which carry that thread's id, state and CPU
// time and the process's everything else, as Linux's do, and since W35-S06
// a mem (BUG-0123), since W48-S02 maps and auxv. Docs:
// WAVE-23-proc-virtio.md.

import (
	"io/fs"
	"strconv"

	"burrow/kernel/fsattr"
)

// taskFiles are the files in every task/<tid>/; mem (BUG-0123: gdb opens a
// thread's) is opened by kernel/proc like the process's; maps and auxv are
// the process's (W48-S02: gdb reads the thread's maps once auxv is there).
var taskFiles = []string{"comm", "stat", "status", "mem", "maps", "auxv"}

const inoTask = 1 << 62 // task inodes: pid, tid and file above this

// threadView is p as its thread task sees it: its id, state, time and
// name, the process's everything else.
func threadView(p *Proc, task *Task) Proc {
	tp := *p
	tp.TGID, tp.PID, tp.State, tp.User, tp.Sys = p.PID, task.TID, task.State, task.User, task.Sys
	if task.Comm != "" {
		tp.Comm = task.Comm
	}
	if task.Start != 0 {
		tp.Start = task.Start // W48-S04: the thread's own start, not its process's
	}
	return tp
}

// threadOwner finds the process whose thread tid is (W35-S06: /proc/<tid>/
// of a thread that is not a process's leader, which Linux serves though it
// lists only processes; gdb reads /proc/<lwp>/status).
func (f *FS) threadOwner(tid int) (Proc, *Task, bool) {
	for _, pid := range f.src.Pids() {
		p, ok := f.src.Process(pid)
		if !ok {
			continue
		}
		for i := range p.Tasks {
			if p.Tasks[i].TID == tid {
				return p, &p.Tasks[i], true
			}
		}
	}
	return Proc{}, nil, false
}

// taskNode is task/, task/<tid>/ or one of its files, for p.
func (f *FS) taskNode(p *Proc, a fsattr.Attr, rest []string) (node, error) {
	if len(rest) == 0 {
		a.Ino += uint64(len(pidFiles) + 1)
		return f.dir("task", a, func() []string {
			names := make([]string, len(p.Tasks))
			for i, t := range p.Tasks {
				names[i] = strconv.Itoa(t.TID)
			}
			return names
		}), nil
	}
	tid, err := strconv.Atoi(rest[0])
	var task *Task
	for i := range p.Tasks {
		if err == nil && p.Tasks[i].TID == tid && rest[0] == strconv.Itoa(tid) {
			task = &p.Tasks[i]
		}
	}
	if task != nil && len(rest) >= 2 && rest[1] == "ns" { // W41-S07: a thread's namespaces are its process's
		return f.nsNode(p, a, rest[2:])
	}
	if task == nil || len(rest) > 2 {
		return node{}, fs.ErrNotExist
	}
	tp := threadView(p, task)
	a.Ino = inoTask | uint64(p.PID)<<24 | uint64(tid)<<4
	if len(rest) == 1 {
		return f.dir(rest[0], a, func() []string { return append(taskFiles[:len(taskFiles):len(taskFiles)], "ns") }), nil
	}
	for i, name := range taskFiles {
		if name != rest[1] {
			continue
		}
		for _, pf := range pidFiles {
			if pf.name == name {
				a.Ino += uint64(i + 1)
				return f.file(name, pf.mode, a, func() []byte { return pf.gen(f, tp.Full()) }), nil
			}
		}
	}
	return node{}, fs.ErrNotExist
}
