package proc

// cgfiles.go - the cgroup2 file system's files as processes use them
// (W39-S04): opening one gives a file whose text is made at the open (the
// pids of cgroup.procs and cgroup.threads as the reader's pid namespace
// names them) and whose every write takes effect at once, as Linux's: the
// limit files through cgroup.FS.Control, cgroup.procs here (a pid, 0 for
// the writer, moves that process; "no internal processes" is EBUSY),
// cgroup.kill (1: SIGKILL to every process in the group and below) and
// cgroup.freeze (1 stops them, 0 continues them, through the group stop of
// W35-S01). Writing wants root's file permission (the files are root's,
// 0644). Docs: docs/04-plan/waves/WAVE-39-jails.md (S04).

import (
	"io"
	"io/fs"
	"strconv"
	"strings"
	"syscall"
	"time"

	"burrow/kernel/cgroup"
)

// cgFile is an open cgroup2 file.
type cgFile struct {
	p    *Process
	fsys cgroup.FS
	g    *cgroup.Group
	name string
	r    *strings.Reader
}

// openCgroup opens name when it is a file of a cgroup2 mount (handled
// false for anything else: directories open as any other).
func (p *Process) openCgroup(name string, flags int) (int64, bool) {
	v, isV := p.files().(interface {
		FSPath(string) (fs.FS, string)
	})
	if !isV {
		return 0, false
	}
	f, inner := v.FSPath(name)
	cf, isC := f.(cgroup.FS)
	if !isC {
		return 0, false
	}
	g, file, ok := cf.Resolve(inner)
	if !ok || file == "" {
		return 0, false
	}
	c := p.Cred()
	if flags&oAccMode != oRDONLY && c.UID[idFS] != 0 && !c.capable(capDACOverride) {
		return -int64(syscall.EACCES), true
	}
	h := &cgFile{p: p, fsys: cf, g: g, name: file, r: strings.NewReader(p.cgText(cf, g, file))}
	d := newFile(h, nil)
	d.path, d.flags = name, flags&^(oCreat|oExcl|oTrunc|oCloexec)
	n, err := p.fds.add(d, 0, flags&oCloexec != 0)
	if err != nil {
		d.unref()
		return errno(err), true
	}
	return int64(n), true
}

// cgText is file's text as p reads it.
func (p *Process) cgText(f cgroup.FS, g *cgroup.Group, file string) string {
	if file != "cgroup.procs" && file != "cgroup.threads" {
		return f.Content(g, file)
	}
	var b strings.Builder
	for _, pid := range g.Procs() {
		if n := p.out(pid); n > 0 {
			b.WriteString(strconv.Itoa(n) + "\n")
		}
	}
	return b.String()
}

func (h *cgFile) Read(b []byte) (int, error) { return h.r.Read(b) }
func (h *cgFile) Close() error               { return nil }
func (h *cgFile) Stat() (fs.FileInfo, error) { return cgInfo(h.name), nil }

// Write applies b at once.
func (h *cgFile) Write(b []byte) (int, error) {
	text := strings.TrimSpace(string(b))
	handled, err := h.fsys.Control(h.g, h.name, text)
	if !handled {
		err = h.p.cgControl(h.g, h.name, text)
	}
	if err != nil {
		return 0, err
	}
	return len(b), nil
}

// cgControl applies the writes that move or signal processes.
func (p *Process) cgControl(g *cgroup.Group, file, text string) error {
	switch file {
	case "cgroup.threads":
		return syscall.EOPNOTSUPP // a domain group: threads move with their process
	case "cgroup.procs":
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 {
			return syscall.EINVAL
		}
		q := p
		if n != 0 {
			p.sys.mu.Lock()
			q = p.lookPID(n)
			p.sys.mu.Unlock()
		}
		if q == nil {
			return syscall.ESRCH
		}
		return q.joinCgroup(g)
	case "cgroup.kill":
		if text != "1" {
			return syscall.EINVAL
		}
		p.sys.signalPids(g.Below(), sigKILL)
		return nil
	case "cgroup.freeze":
		if text != "0" && text != "1" {
			return syscall.EINVAL
		}
		g.Tree().SetFrozen(g, text == "1")
		sig := sigSTOP
		if text == "0" {
			sig = sigCONT
		}
		p.sys.signalPids(g.Below(), sig)
		return nil
	}
	return syscall.EINVAL
}

// signalPids sends sig from the kernel to each global pid.
func (s *System) signalPids(pids []int, sig int) {
	s.mu.Lock()
	var to []*Process
	for _, pid := range pids {
		if q := s.byPID[pid]; q != nil && !q.zombie {
			to = append(to, q)
		}
	}
	s.mu.Unlock()
	for _, q := range to {
		q.send(sig, sigInfo{signo: int32(sig), code: siKernel})
	}
}

type cgInfo string

func (i cgInfo) Name() string       { return string(i) }
func (i cgInfo) Size() int64        { return 0 }
func (i cgInfo) Mode() fs.FileMode  { return 0o644 }
func (i cgInfo) ModTime() time.Time { return time.Time{} }
func (i cgInfo) IsDir() bool        { return false }
func (i cgInfo) Sys() any           { return nil }

var _ io.Writer = (*cgFile)(nil)
