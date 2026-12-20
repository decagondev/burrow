package proc

// oomscore.go - /proc/<pid>/oom_score_adj (W41-S05): conmon and OCI
// runtimes write it (conmon -1000 for itself, the config's
// process.oomScoreAdj for a container). Burrow's out-of-memory killer
// picks the process whose allocation failed, so the value is kept and
// read back but chooses nothing. A process may lower its own only with
// CAP_SYS_RESOURCE, as Linux; any other's is EPERM. Not inherited by a
// fork's child (Linux's is). Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S05).

import (
	"io"
	"io/fs"
	"strconv"
	"strings"
	"syscall"
)

const (
	oomAdjMin = -1000
	oomAdjMax = 1000
)

// openOOM opens proc/<pid>/oom_score_adj for writing.
func (p *Process) openOOM(name string) (fs.File, int64, bool) {
	parts := p.procParts(name) // BUG-0229: wherever its /proc is mounted
	if len(parts) != 3 || parts[0] != "proc" || parts[2] != "oom_score_adj" {
		return nil, 0, false
	}
	if pid, err := strconv.Atoi(parts[1]); err != nil || p.in(pid) != p.PID { // its number in its own pid namespace
		return nil, -int64(syscall.EPERM), true
	}
	return &oomFile{p: p}, 0, true
}

// OOMScoreAdj is p's value (procfs).
func (p *Process) OOMScoreAdj() int { return int(p.oomAdj.Load()) }

// oomFile is an open oom_score_adj; conmon opens it read-write and reads
// it before it writes, so a read gives the value once, then EOF.
type oomFile struct {
	p    *Process
	read bool
}

func (o *oomFile) Write(b []byte) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(string(b)))
	switch {
	case err != nil || v < oomAdjMin || v > oomAdjMax:
		return 0, syscall.EINVAL
	case v < int(o.p.oomAdj.Load()) && !o.p.mayLowerOOM():
		return 0, syscall.EACCES
	}
	o.p.oomAdj.Store(int32(v))
	return len(b), nil
}
func (o *oomFile) Read(b []byte) (int, error) {
	if o.read {
		return 0, io.EOF
	}
	o.read = true
	return copy(b, strconv.Itoa(o.p.OOMScoreAdj())+"\n"), nil
}
func (o *oomFile) Close() error               { return nil }
func (o *oomFile) Stat() (fs.FileInfo, error) { return anonInfo("oom_score_adj"), nil }

func (p *Process) mayLowerOOM() bool {
	c := p.Cred()
	return c.capable(capSysResource)
}
