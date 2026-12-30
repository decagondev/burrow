package procfs

// format.go - the files' contents, field for field as proc(5) gives them:
// a pid's stat (52 fields, CPU time since W23-S02), statm, status, cmdline,
// environ and comm, and the system's uptime, loadavg, meminfo, version and
// filesystems. Docs: WAVE-23-proc-virtio.md.

import (
	"encoding/binary"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"
)

// pidFiles are the files in every /proc/<pid>/.
var pidFiles = []struct {
	name string
	mode fs.FileMode
	gen  func(f *FS, p *Proc) []byte
}{
	{"auxv", 0o400, func(_ *FS, p *Proc) []byte { return auxv(p.Auxv) }},          // W48-S02: .NET's createdump reads it
	{"cgroup", fileMode, func(_ *FS, p *Proc) []byte { return []byte(p.Cgroup) }}, // W39-S04
	{"cmdline", fileMode, func(_ *FS, p *Proc) []byte { return nulList(p.Cmdline) }},
	{"comm", fileMode, func(_ *FS, p *Proc) []byte { return []byte(p.Comm + "\n") }},
	{"coredump_filter", 0o644, func(_ *FS, p *Proc) []byte { return []byte(fmt.Sprintf("%08x\n", p.CoredumpFilter)) }}, // W44-S05: written through kernel/proc (corepattern.go)
	{"cpuset", fileMode, func(*FS, *Proc) []byte { return []byte("/\n") }},                                             // W53-S01: restic reads it; one cpuset, the root
	{"environ", 0o400, func(_ *FS, p *Proc) []byte { return nulList(p.Environ) }},
	{"gid_map", 0o644, func(_ *FS, p *Proc) []byte { return []byte(orDefault(p.GIDMap, initialIDMap)) }},           // W41-S08: written through kernel/proc (idmap.go)
	{"loginuid", 0o644, func(_ *FS, p *Proc) []byte { return []byte(strconv.FormatUint(uint64(p.LoginUID), 10)) }}, // W37-S02: written through kernel/proc (loginuid.go)
	{"maps", fileMode, func(_ *FS, p *Proc) []byte { return []byte(maps(p)) }},
	{"mem", 0o600, func(*FS, *Proc) []byte { return nil }},                                           // W35-S02: opened by kernel/proc (ptracemem.go)
	{"mountinfo", fileMode, func(f *FS, p *Proc) []byte { return []byte(mountinfo(f.mountsOf(p))) }}, // W39-S01
	{"mounts", fileMode, func(f *FS, p *Proc) []byte { return []byte(mounts(f.mountsOf(p))) }},
	{"oom_score_adj", 0o644, func(_ *FS, p *Proc) []byte { return []byte(strconv.Itoa(p.OOMScoreAdj) + "\n") }}, // W41-S05: written through kernel/proc (oomscore.go)
	{"setgroups", 0o644, func(_ *FS, p *Proc) []byte { return []byte(orDefault(p.Setgroups, "allow\n")) }},      // W41-S01
	{"sessionid", fileMode, func(_ *FS, p *Proc) []byte { return []byte(strconv.FormatUint(uint64(p.SessionID), 10)) }},
	{"smaps", fileMode, func(_ *FS, p *Proc) []byte { return []byte(smaps(p)) }}, // W45-S03
	{"stat", fileMode, func(_ *FS, p *Proc) []byte { return []byte(statLine(p)) }},
	{"statm", fileMode, func(_ *FS, p *Proc) []byte { return []byte(statm(p)) }},
	{"status", fileMode, func(f *FS, p *Proc) []byte { return []byte(status(p, f.st.CPUs)) }},
	{"uid_map", 0o644, func(_ *FS, p *Proc) []byte { return []byte(orDefault(p.UIDMap, initialIDMap)) }}, // W41-S01
}

// systemFiles are the files at the root.
var systemFiles = []struct {
	name string
	gen  func(f *FS) []byte
}{
	{"cmdline", func(f *FS) []byte { return []byte(f.st.Cmdline + "\n") }}, // W48-S05
	{"cpuinfo", func(f *FS) []byte { return []byte(cpuinfo(f.st.CPU, f.st.CPUs)) }},
	{"diskstats", func(f *FS) []byte { // W47-S01
		if f.st.Diskstats == nil {
			return nil
		}
		return f.st.Diskstats()
	}},
	{"filesystems", func(*FS) []byte { return []byte(filesystems) }},
	{"loadavg", func(f *FS) []byte { return []byte(loadavg(f.src.Load())) }},
	{"meminfo", func(f *FS) []byte { return []byte(meminfo(f.src.Memory())) }},
	{"partitions", func(f *FS) []byte { // W42-S06
		if f.st.Partitions == nil {
			return []byte("major minor  #blocks  name\n\n")
		}
		return f.st.Partitions()
	}},
	{"stat", func(f *FS) []byte { return []byte(statFile(f)) }},
	{"uptime", func(f *FS) []byte { return []byte(uptime(f.src.Uptime(), idle(f))) }},
	{"version", func(f *FS) []byte { return []byte(version(f.src.Uname())) }},
}

// Randomizer is a Source that says whether programs get random layouts.
type Randomizer interface{ Randomizes() bool }

// initialIDMap is uid_map and gid_map in the initial user namespace: every
// id maps to itself (W41-S01; a namespace's own maps since S08).
const initialIDMap = "         0          0 4294967295\n"

// orDefault is s, or def when s is empty.
func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// kernelFiles are sys/kernel's, each one line.
var kernelFiles = []struct {
	name string
	gen  func(f *FS) string
}{
	{"hostname", func(f *FS) string { return f.src.Uname().Node }},
	{"domainname", func(f *FS) string { return f.src.Uname().Domain }},
	{"ostype", func(f *FS) string { return f.src.Uname().Sys }},
	{"osrelease", func(f *FS) string { return f.src.Uname().Release }},
	{"version", func(f *FS) string { return f.src.Uname().Version }},
	{"pid_max", func(*FS) string { return fmt.Sprint(pidMax) }},
	{"overflowuid", func(*FS) string { return "65534" }}, // W52-S04: what an unmapped id reads as (kernel/proc/userns.go); bubblewrap reads both
	{"overflowgid", func(*FS) string { return "65534" }},
	{"cap_last_cap", func(*FS) string { return "40" }}, // W41-S01: CAP_CHECKPOINT_RESTORE, the last of kernel/proc/capability.go's
	{"randomize_va_space", func(f *FS) string { // W38-S05
		if r, ok := f.src.(Randomizer); ok && !r.Randomizes() {
			return "0"
		}
		return "2"
	}},
}

// the kinds of file system the VFS mounts (the mount table's names)
const filesystems = "nodev\ttarfs\nnodev\tramfs\nnodev\tdevfs\nnodev\tproc\nnodev\tsysfs\nnodev\ttmpfs\nnodev\tcgroup2\nnodev\tdevpts\nnodev\tmqueue\nnodev\toverlay\n" +
	"\tfat32\n\tvfat\n\text2\n\text3\n\text4\n\texfat\n\tntfs\n\tntfs3\n"

// auxv is the vector as Linux's /proc/<pid>/auxv gives it: each word in
// the machine's order, (type, value) pairs ending with AT_NULL's.
func auxv(words []uint64) []byte {
	b := make([]byte, 8*len(words))
	for i, w := range words {
		binary.LittleEndian.PutUint64(b[8*i:], w)
	}
	return b
}

// nulList is each string followed by a NUL (cmdline, environ).
func nulList(ss []string) []byte {
	var b []byte
	for _, s := range ss {
		b = append(append(b, s...), 0)
	}
	return b
}

func ticks(d time.Duration) uint64 { return uint64(d / (time.Second / clockTicks)) }

// statLine is /proc/<pid>/stat: pid (comm) state, then 49 numbers.
func statLine(p *Proc) string {
	rss := p.RSSBytes / pageBytes
	exitSignal := 17 // SIGCHLD
	return fmt.Sprintf("%d (%s) %c %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d %d\n",
		p.PID, p.Comm, p.State, p.PPID, p.PGID, p.SID, p.TTY, p.TPGID,
		0,          // flags
		0, 0, 0, 0, // minflt cminflt majflt cmajflt
		ticks(p.User), ticks(p.Sys), ticks(p.ChildUser), ticks(p.ChildSys),
		20, 0, // priority nice
		p.Threads, 0, ticks(p.Start), p.SizeBytes, rss,
		^uint64(0),    // rsslim
		0, 0, 0, 0, 0, // startcode endcode startstack kstkesp kstkeip
		p.SigPending, p.SigBlocked, p.SigIgnored, p.SigCaught,
		0, 0, 0, exitSignal, // wchan nswap cnswap exit_signal
		0, 0, 0, 0, // processor rt_priority policy delayacct_blkio_ticks
		0, 0, // guest_time cguest_time
		0, 0, p.BrkStart, // start_data end_data start_brk
		0, 0, 0, 0, // arg_start arg_end env_start env_end
		0) // exit_code
}

// statm is /proc/<pid>/statm, in pages: size resident shared text lib data dt.
func statm(p *Proc) string {
	return fmt.Sprintf("%d %d 0 0 0 0 0\n", p.SizeBytes/pageBytes, p.RSSBytes/pageBytes)
}

var stateNames = map[byte]string{'R': "R (running)", 'S': "S (sleeping)", 'T': "T (stopped)", 'Z': "Z (zombie)"}

// status is /proc/<pid>/status: "Key:\tvalue" lines; a zombie and the
// kernel's init have no memory lines, as on Linux.
func status(p *Proc, cpus int) string {
	var b strings.Builder
	line := func(k, format string, v ...any) { fmt.Fprintf(&b, "%s:\t"+format+"\n", append([]any{k}, v...)...) }
	line("Name", "%s", p.Comm)
	line("Umask", "%04o", p.Umask)
	line("State", "%s", stateNames[p.State])
	tgid := p.PID
	if p.TGID != 0 {
		tgid = p.TGID
	}
	line("Tgid", "%d", tgid)
	line("Ngid", "0")
	line("Pid", "%d", p.PID)
	line("PPid", "%d", p.PPID)
	line("TracerPid", "0")
	line("Uid", "%d\t%d\t%d\t%d", p.UID[0], p.UID[1], p.UID[2], p.UID[3])
	line("Gid", "%d\t%d\t%d\t%d", p.GID[0], p.GID[1], p.GID[2], p.GID[3])
	line("FDSize", "%d", max(64, len(p.Files)))
	var groups strings.Builder
	for _, g := range p.Groups {
		fmt.Fprintf(&groups, "%d ", g)
	}
	line("Groups", "%s", groups.String())
	if len(p.NSpid) > 0 { // W39-S03
		ns := func(v []int) string {
			var b strings.Builder
			for i, n := range v {
				if i > 0 {
					b.WriteByte('\t')
				}
				fmt.Fprintf(&b, "%d", n)
			}
			return b.String()
		}
		line("NStgid", "%s", ns(p.NSpid))
		line("NSpid", "%s", ns(p.NSpid))
		line("NSpgid", "%s", ns(p.NSpgid))
		line("NSsid", "%s", ns(p.NSsid))
	}
	if p.State != 'Z' && !p.Kernel {
		line("VmPeak", "%8d kB", p.SizeBytes>>10)
		line("VmSize", "%8d kB", p.SizeBytes>>10)
		line("VmLck", "%8d kB", p.LockedBytes>>10) // W53-S01
		line("VmHWM", "%8d kB", p.RSSBytes>>10)
		line("VmRSS", "%8d kB", p.RSSBytes>>10)
		line("VmData", "%8d kB", p.DataBytes>>10) // W48-S04
		line("VmStk", "%8d kB", p.StackBytes>>10)
		line("VmSwap", "%8d kB", 0)
	}
	line("Threads", "%d", p.Threads)
	line("SigQ", "0/%d", sigQueueMax)
	line("SigPnd", "%016x", p.SigPending)
	line("ShdPnd", "%016x", p.SigPending)
	line("SigBlk", "%016x", p.SigBlocked)
	line("SigIgn", "%016x", p.SigIgnored)
	line("SigCgt", "%016x", p.SigCaught)
	line("CapInh", "%016x", p.CapInh)
	line("CapPrm", "%016x", p.CapPrm)
	line("CapEff", "%016x", p.CapEff)
	line("CapBnd", "%016x", p.CapBnd)
	line("CapAmb", "%016x", p.CapAmb)
	line("NoNewPrivs", "%d", b2i(p.NoNewPrivs))
	line("Seccomp", "%d", p.Seccomp)
	line("Seccomp_filters", "%d", p.SeccompN)
	line("Cpus_allowed_list", "0-%d", max(0, cpus-1))
	return b.String()
}

const sigQueueMax = 7823 // RLIMIT_SIGPENDING's usual value

// uptime: the time since boot and every CPU's idle time together.
func uptime(up, idle time.Duration) string {
	return fmt.Sprintf("%.2f %.2f\n", up.Seconds(), idle.Seconds())
}

func loadavg(l Load) string {
	return fmt.Sprintf("%.2f %.2f %.2f %d/%d %d\n", l.Avg[0], l.Avg[1], l.Avg[2], l.Running, l.Threads, l.LastPID)
}

// meminfo is /proc/meminfo; there is no swap. The page cache (W33-S01) is
// Cached, and counts as available: it gives its pages back on demand.
func meminfo(m Memory) string {
	anon := m.Total - m.Free
	anon -= min(anon, m.Shared+m.Cached+m.Kernel)
	var b strings.Builder
	for _, kv := range []struct {
		k string
		v uint64
	}{
		{"MemTotal", m.Total}, {"MemFree", m.Free}, {"MemAvailable", m.Free + m.Cached},
		{"Buffers", 0}, {"Cached", m.Cached}, {"SwapCached", 0}, {"Active", 0}, {"Inactive", 0},
		{"Slab", m.Kernel}, {"SwapTotal", 0}, {"SwapFree", 0}, {"Dirty", 0}, {"Writeback", 0},
		{"AnonPages", anon}, {"Mapped", m.Mapped}, {"Shmem", m.Shared},
	} {
		fmt.Fprintf(&b, "%-16s%8d kB\n", kv.k+":", kv.v>>10)
	}
	return b.String()
}

func version(u Uname) string {
	return fmt.Sprintf("%s version %s (burrow@%s) %s\n", u.Sys, u.Release, u.Node, u.Version)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
