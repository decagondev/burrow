package proc

// corepattern.go - where a core goes and what it holds (W44-S05):
// /proc/sys/kernel/core_pattern (one per system, "core" at boot, written
// by root through procfs) expanded as Linux's format_corename, and
// /proc/<pid>/coredump_filter (corememory.go's bits, in hexadecimal; a
// process writes its own, fork and execve keep it). The specifiers are %%,
// %p and %P (the pid in its namespace and the first), %i and %I (the
// thread's), %u, %g, %s, %t, %h, %e, %E (the path, '/' as '!'), %c and %d;
// an unknown one is dropped, a '/' in a name is '!'. Never expands to a
// pipe: a pattern starting with '|' writes no core (coredump.go). openCore
// makes the file.
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S05).

import (
	"errors"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"syscall"
	"time"

	"burrow/kernel/vfs"
)

const corePatternMax = 128 // Linux's CORENAME_MAX_SIZE

// CorePattern is /proc/sys/kernel/core_pattern's value.
func (s *System) CorePattern() string {
	if p := s.corePat.Load(); p != nil {
		return *p
	}
	return "core"
}

// SetCorePattern takes a new pattern (procfs; root's file): its first line.
func (s *System) SetCorePattern(v string) error {
	v, _, _ = strings.Cut(v, "\n")
	if len(v) >= corePatternMax {
		return syscall.EINVAL
	}
	s.corePat.Store(&v)
	return nil
}

// CoreFilter is p's coredump_filter.
func (p *Process) CoreFilter() uint32 { return p.coreFilter.Load() ^ defaultCoreFilter }

// coreName expands pattern for p ending with sig in thread tid (0: the
// main thread).
func (p *Process) coreName(pattern string, sig, tid int) string {
	c := p.Cred()
	soft, _ := p.limits(rlimitCore)
	node, _ := p.jail().uts.host()
	if tid == 0 {
		tid = p.PID
	}
	p.mu.Lock()
	name := comm(p.Path)
	if p.main != nil {
		name = p.main.nameLocked()
	}
	p.mu.Unlock()
	itoa := strconv.Itoa
	return expandCore(pattern, map[byte]string{
		'p': itoa(p.out(p.PID)), 'P': itoa(p.PID), 'i': itoa(p.out(tid)), 'I': itoa(tid),
		'u': strconv.FormatUint(uint64(c.UID[idReal]), 10), 'g': strconv.FormatUint(uint64(c.GID[idReal]), 10),
		's': itoa(sig), 't': strconv.FormatInt(time.Now().Unix(), 10), 'h': node, 'e': name, 'E': p.Path,
		'c': strconv.FormatUint(soft, 10), 'd': "1", // only a dumpable process gets here
	})
}

// expandCore is pattern with each %x replaced by vals[x] ('/' as '!'),
// %% by %, and an unknown specifier dropped.
func expandCore(pattern string, vals map[byte]string) string {
	var b strings.Builder
	for i := 0; i < len(pattern); i++ {
		switch {
		case pattern[i] != '%' || i+1 == len(pattern):
			b.WriteByte(pattern[i])
		case pattern[i+1] == '%':
			b.WriteByte('%')
			i++
		default:
			i++
			b.WriteString(strings.ReplaceAll(vals[pattern[i]], "/", "!"))
		}
	}
	return b.String()
}

// openCoreFilter opens proc/<pid>/coredump_filter of p itself for writing.
func (p *Process) openCoreFilter(name string) (fs.File, int64, bool) {
	parts := p.procParts(name) // BUG-0229: wherever its /proc is mounted
	if len(parts) != 3 || parts[0] != "proc" || parts[2] != "coredump_filter" {
		return nil, 0, false
	}
	if pid, err := strconv.Atoi(parts[1]); err != nil || p.in(pid) != p.PID {
		return nil, -int64(syscall.EPERM), true
	}
	return &filterFile{p: p}, 0, true
}

// filterFile is an open coredump_filter: a read gives the value once.
type filterFile struct {
	p    *Process
	read bool
}

func (f *filterFile) Write(b []byte) (int, error) {
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 0, 32)
	if err != nil {
		return 0, syscall.EINVAL
	}
	f.p.coreFilter.Store(uint32(v) ^ defaultCoreFilter)
	return len(b), nil
}

func (f *filterFile) Read(b []byte) (int, error) {
	if f.read {
		return 0, io.EOF
	}
	f.read = true
	return copy(b, CoreFilterText(f.p.CoreFilter())), nil
}
func (f *filterFile) Close() error               { return nil }
func (f *filterFile) Stat() (fs.FileInfo, error) { return anonInfo("coredump_filter"), nil }

// CoreFilterText is coredump_filter as Linux prints it.
func CoreFilterText(v uint32) string { return strconv.FormatUint(uint64(v)|1<<32, 16)[1:] + "\n" }

// openCore creates or truncates the core file name as p, 0600; an existing
// file must be a regular file p owns, with no other link.
func (p *Process) openCore(raw string) (*wfile, error) {
	name, err := p.resolvePath(raw, false)
	if err != nil {
		return nil, err
	}
	c := p.Cred()
	info, statErr := p.statPath(name, false)
	exists := statErr == nil
	const flags = oCreat | oWRONLY | oTrunc | oNofollow
	switch {
	case exists && !info.Mode().IsRegular():
		return nil, syscall.EISDIR
	case exists && !c.isOwner(info):
		return nil, syscall.EPERM
	case exists && linkCount(info) > 1:
		return nil, syscall.EMLINK
	}
	if e := p.mayOpen(&c, name, info, exists, flags); e != 0 {
		return nil, syscall.Errno(-e)
	}
	if e := p.mayOpenFlags(name, exists, flags); e != 0 {
		return nil, syscall.Errno(-e)
	}
	if e := p.mayOpenMount(name, info, exists, flags); e != 0 {
		return nil, syscall.Errno(-e)
	}
	f, err := p.writable(name, exists, flags, p.newAttrs(&c, name, 0o600, false))
	if err != nil {
		return nil, err
	}
	w, ok := f.(*wfile)
	if !ok {
		f.Close()
		return nil, errors.New("not a regular file")
	}
	if !exists {
		p.sys.noteCreated(name, false)
	}
	return w, nil
}

// linkCount is info's number of names, 1 when the file system keeps none.
func linkCount(info fs.FileInfo) uint64 {
	if a, ok := vfs.AttrOf(info); ok && a.Nlink > 0 {
		return uint64(a.Nlink)
	}
	return 1
}
