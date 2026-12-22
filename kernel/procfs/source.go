// Package procfs is /proc (W23-S01): an io/fs.FS whose files are generated
// when they are opened, from a snapshot of the process table that a Source
// gives, and formatted exactly as Linux's proc(5) says, so busybox, musl and
// Go read them unchanged. It never imports kernel/proc (kernel/proc's
// System implements Source) and never holds a lock of its own: each open is
// one snapshot. Docs: docs/04-plan/waves/WAVE-23-proc-virtio.md.
package procfs

import (
	"time"

	"burrow/kernel/vfs"
)

// Source is what /proc shows: the process table and the system's numbers.
type Source interface {
	Pids() []int                  // live processes and zombies, ascending
	Process(pid int) (Proc, bool) // a snapshot of one; false once it is gone
	Uptime() time.Duration        // since boot
	Load() Load
	Memory() Memory
	Uname() Uname
	CPUs() []CPUTime // each online CPU's time (W23-S02)
	Mounts() []Mount // the mount table (W23-S03)
	// MayTrace says whether c may read pid's descriptors and links: the
	// same user, or root (W23-S03).
	MayTrace(c vfs.Caller, pid int) bool
}

// Local is a Source whose numbers are a pid namespace's (W39-S03): the
// caller's number there, 0 when it is not in it.
type Local interface {
	Local(c vfs.Caller) int
}

// Proc is one process as /proc/<pid>/ shows it.
type Proc struct {
	PID, PPID, PGID, SID  int
	TTY                   int  // the controlling terminal's device number (major<<8 | minor)
	TPGID                 int  // its foreground process group, -1 for none
	State                 byte // 'R' running, 'S' sleeping (in a system call), 'Z' zombie
	Comm                  string
	Cmdline, Environ      []string
	Auxv                  []uint64 // execve's auxiliary vector, AT_NULL last (W48-S02)
	Threads               int
	Start                 time.Duration // since boot
	UID, GID              [4]uint32     // real, effective, saved, file system
	Groups                []uint32
	Umask                 uint32
	SizeBytes, RSSBytes   uint64 // address space reserved, and pages present
	DataBytes, StackBytes uint64 // private writable memory but the stack, and the stack (VmData, VmStk)
	LockedBytes           uint64 // mlock'd memory (VmLck, W53-S01)
	SigPending            uint64 // process-directed, and the main thread's
	SigBlocked            uint64 // the main thread's mask
	SigIgnored            uint64
	SigCaught             uint64
	BrkStart, Brk         uint64
	Files                 []FD    // open descriptors (W23-S03)
	Exe, Cwd              string  // the program's path and the working directory
	Root                  string  // its root directory (chroot, W39-S01); "" is "/"
	NS                    []NS    // its namespaces (W39-S02)
	NSpid, NSpgid, NSsid  []int   // its numbers from the mount's pid namespace down (W39-S03)
	Cgroup                string  // /proc/<pid>/cgroup's text (W39-S04)
	Mounts                []Mount // its mount namespace's table (W39-S02); nil: Source.Mounts
	Maps                  []Map
	Kernel                bool
	User, Sys             time.Duration // CPU time (W23-S02)
	ChildUser, ChildSys   time.Duration // its reaped children's
	Tasks                 []Task        // its threads (task/)
	TGID                  int           // in a task's view, the process's pid (0: PID)
	// More fills the fields that are dear to gather (BUG-0211: the sizes,
	// Maps, Files, Mounts); nil when they are already there. A walk through
	// the pid's directory never calls it, a file's text does (Full); fd/
	// gathers only Files (WithFiles).
	More func(*Proc)
	// MoreFiles fills Files alone (BUG-0262: /proc/<pid>/fd need not
	// gather the memory map too); Full runs it as well.
	MoreFiles           func(*Proc)
	OOMScoreAdj         int    // W41-S05: kept, chooses nothing (kernel/proc/oomscore.go)
	CoredumpFilter      uint32 // W44-S05: which mappings a core holds (kernel/proc/corememory.go)
	LoginUID, SessionID uint32 // audit's login uid and session (W37-S02; 4294967295: unset)
	CapInh, CapPrm      uint64 // capability sets (W38-S01)
	CapEff, CapBnd      uint64
	CapAmb              uint64
	NoNewPrivs          bool
	UIDMap, GIDMap      string // W41-S08: its user namespace's maps ("": the initial one's)
	Setgroups           string // W41-S08: "allow\n" or "deny\n" ("": the initial one's)
	Seccomp, SeccompN   int    // the main thread's seccomp mode and filters (W38-S02)
}

// Task is one thread of a process.
type Task struct {
	TID       int
	State     byte
	User, Sys time.Duration
	Comm      string        // its name (W29-S03)
	Start     time.Duration // since boot (W48-S04: .NET's ProcessThread.StartTime)
}

// Load is /proc/loadavg: the 1, 5 and 15 minute averages of runnable
// threads, the threads runnable now and in all, and the last pid given.
type Load struct {
	Avg              [3]float64
	Running, Threads int
	LastPID          int
}

// Memory is RAM as /proc/meminfo shows it. Cached: the page cache (W33-S01);
// Mapped: what mappings hold of it (S02); Kernel: the Go kernel's own memory
// (S04), shown as Slab.
type Memory struct{ Total, Free, Shared, Cached, Mapped, Kernel uint64 }

// Uname is what uname(2) says, which /proc/version and sys/kernel repeat.
type Uname struct{ Sys, Node, Release, Version, Domain string }

// Static is what /proc knows from boot: the CPUs and when it started.
type Static struct {
	CPU  CPU
	CPUs int
	Boot time.Time // the modification time of every file
	// Partitions is /proc/partitions (W42-S06: kernel/sysblock's); nil
	// shows the header alone.
	Partitions func() []byte
	// Diskstats is /proc/diskstats (W47-S01: kernel/sysblock's); nil shows
	// nothing.
	Diskstats func() []byte
	// Cmdline is the kernel's arguments, the boot's kargs words (W48-S05:
	// .NET's tests read /proc/cmdline); empty shows an empty line.
	Cmdline string
}

const (
	clockTicks = 100  // USER_HZ: what stat's times count in
	pageBytes  = 4096 // rss and statm count pages
	pidMax     = 4194304
)

// Full is p with its dear fields gathered (once).
func (p *Proc) Full() *Proc {
	p.WithFiles()
	if more := p.More; more != nil {
		p.More = nil
		more(p)
	}
	return p
}

// WithFiles is p with its descriptors gathered (once), and nothing else
// dear: what /proc/<pid>/fd and fdinfo show (BUG-0262).
func (p *Proc) WithFiles() *Proc {
	if files := p.MoreFiles; files != nil {
		p.MoreFiles = nil
		files(p)
	}
	return p
}
