package proc_test

// bug0255_test.go - execve of a set-id program under a tracer, and the
// moments around it. BUG-0255: a program whose tracer holds no
// CAP_SYS_PTRACE gains no ids (Linux's LSM_UNSAFE_PTRACE); one traced by
// root still does, and no tracer attaches between the choice of the ids and
// the new program. BUG-0254: the ids come from the file that was opened,
// not from the path again. BUG-0272: /proc/<pid>/mem and process_vm_readv
// name the memory they were allowed, not one an execve put in its place.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md.

import (
	"io"
	"io/fs"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"burrow/kernel/klog"
	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
	"burrow/kernel/vfs"
)

func setidFile() *fstest.MapFile {
	return &fstest.MapFile{Data: program(), Mode: 0o755 | fs.ModeSetuid | fs.ModeSetgid, Sys: vfs.Attr{UID: 1000, GID: 1000}}
}

// traceable is a process of user 2000 that may be traced again after its
// change of ids (prctl PR_SET_DUMPABLE), as a login's programs may.
func (r *rig) traceable() *proc.Process {
	p := r.user(2000)
	r.call(p, 157, 4, 1)
	return p
}

// tracedExec runs /bin/setid in a child of p that asked to be traced and
// (as root) became user 2000: its effective uid and gid.
func tracedExec(t *testing.T, r *rig, p *proc.Process) (uid, gid int64) {
	t.Helper()
	r.str(p, scratch+64, "/bin/setid")
	child, kid := r.forkChild(p, p.TID())
	if e := r.callAs(kid, nrPtrace, ptTraceme); e != 0 {
		t.Fatalf("PTRACE_TRACEME = %d", e)
	}
	r.callAs(kid, nrSetresgid, 2000, 2000, 2000)
	r.callAs(kid, nrSetresuid, 2000, 2000, 2000)
	r.nu.Inject(proc.Request{TID: kid, Nr: 59, Args: [6]uint64{scratch + 64}})
	if got, st := r.waitStatus(p, child, wAll); got != child || st != sigTRAP<<8|0x7F {
		t.Fatalf("wait4 after the traced execve = %d, status %#x", got, st)
	}
	r.pt(p, ptCont, uint64(child), 0, 0)
	if v := r.await(kid); v != 0 {
		t.Fatalf("execve = %d", v)
	}
	q, _ := r.sys.Process(int(child))
	uid, gid = int64(q.UID[1]), int64(q.GID[1])
	r.sys.Kill(child, sigKILL)
	return uid, gid
}

func TestBUG0255TracedSetidGainsNothing(t *testing.T) {
	r := newRigWith(t, fstest.MapFS{"bin/setid": setidFile()})
	if u, g := tracedExec(t, r, r.user(2000)); u != 2000 || g != 2000 {
		t.Errorf("a set-id program traced by its user: euid %d egid %d, want 2000 2000", u, g)
	}
	if u, g := tracedExec(t, r, r.spawn()); u != 1000 || g != 1000 {
		t.Errorf("a set-id program traced by root: euid %d egid %d, want 1000 1000", u, g)
	}
}

// TestBUG0255TracemeByTheChild: PTRACE_TRACEME goes by the child's own
// credentials: a root parent of a user's child does not make it safe.
func TestBUG0255TracemeByTheChild(t *testing.T) {
	r := newRigWith(t, fstest.MapFS{"bin/setid": setidFile()})
	p := r.spawn()
	r.str(p, scratch+64, "/bin/setid")
	child, kid := r.forkChild(p, p.TID())
	r.callAs(kid, nrSetresgid, 2000, 2000, 2000)
	r.callAs(kid, nrSetresuid, 2000, 2000, 2000)
	if e := r.callAs(kid, nrPtrace, ptTraceme); e != 0 {
		t.Fatalf("PTRACE_TRACEME = %d", e)
	}
	r.nu.Inject(proc.Request{TID: kid, Nr: 59, Args: [6]uint64{scratch + 64}})
	r.waitStatus(p, child, wAll)
	if q, _ := r.sys.Process(int(child)); q.UID[1] != 2000 || q.GID[1] != 2000 {
		t.Errorf("euid %d egid %d, want 2000 2000", q.UID[1], q.GID[1])
	}
	r.sys.Kill(child, sigKILL)
}

// gateFS serves the file called gate through one whose read number at waits
// (bin/setid's second is the loader's, after execve chose the ids), and bin/swap, which is a plain program
// of root's when first opened and a set-id one from then on.
type gateFS struct {
	fstest.MapFS
	gate             string
	at               int32
	once             sync.Once
	entered, release chan struct{}
	swapped          atomic.Bool
}

type gateFile struct {
	fs.File
	g     *gateFS
	reads atomic.Int32
}

func (f *gateFile) ReadAt(b []byte, off int64) (int, error) {
	if f.reads.Add(1) == f.g.at {
		f.g.once.Do(func() { close(f.g.entered); <-f.g.release })
	}
	return f.File.(io.ReaderAt).ReadAt(b, off)
}

func (g *gateFS) real(name string) string {
	if name == "bin/swap" && g.swapped.Load() {
		return "bin/setid"
	}
	return name
}

func (g *gateFS) Open(name string) (fs.File, error) {
	f, err := g.MapFS.Open(g.real(name))
	switch {
	case err != nil:
	case name == "bin/swap":
		g.swapped.Store(true)
	case name == g.gate:
		return &gateFile{File: f, g: g}, nil
	}
	return f, err
}

func (g *gateFS) Stat(name string) (fs.FileInfo, error) { return g.MapFS.Stat(g.real(name)) }

func gateRig(t *testing.T, gate string, at int32) (*rig, *gateFS) {
	nu := proctest.New()
	r := &rig{t: t, nu: nu, console: &syncBuf{}, log: &syncBuf{}}
	g := &gateFS{gate: gate, at: at, MapFS: fstest.MapFS{
		"bin/prog":  {Data: program(), Mode: 0o755},
		"bin/swap":  {Data: program(), Mode: 0o755},
		"bin/setid": setidFile(),
		"etc/iov":   {Data: iovFile(), Mode: 0o644},
	}, entered: make(chan struct{}), release: make(chan struct{})}
	r.sys = proc.NewSystem(nu, g, r.console, klog.New(r.log, klog.Info))
	go r.sys.Serve()
	return r, g
}

// TestBUG0255NoAttachDuringExec: a user's PTRACE_ATTACH that comes while
// their other process loads a set-id program waits, and is then refused.
func TestBUG0255NoAttachDuringExec(t *testing.T) {
	r, g := gateRig(t, "bin/setid", 2)
	tracer, target := r.user(2000), r.traceable()
	r.str(target, scratch, "/bin/setid")
	r.nu.Inject(proc.Request{TID: target.TID(), Nr: 59, Args: [6]uint64{scratch}})
	<-g.entered
	r.nu.Inject(proc.Request{TID: tracer.TID(), Nr: nrPtrace, Args: [6]uint64{ptAttach, uint64(target.PID)}})
	select {
	case v := <-r.nu.Thread(tracer.TID()).Replies:
		t.Errorf("PTRACE_ATTACH during the execve was answered: %d", v)
		close(g.release)
		return
	case <-time.After(50 * time.Millisecond):
	}
	close(g.release)
	if v := r.await(target.TID()); v != 0 {
		t.Fatalf("execve = %d", v)
	}
	if v := r.await(tracer.TID()); v != -int64(syscall.EPERM) {
		t.Errorf("PTRACE_ATTACH after the set-id execve = %d, want -EPERM", v)
	}
	if u := r.call(target, nrGeteuid); u != 1000 {
		t.Errorf("the untraced set-id program's euid = %d, want 1000", u)
	}
}

// TestBUG0254IdsOfTheOpenedFile: the path names a set-id program only after
// execve opened it: the plain program that runs keeps the caller's ids.
func TestBUG0254IdsOfTheOpenedFile(t *testing.T) {
	r, g := gateRig(t, "bin/setid", 2)
	p := r.user(2000)
	if e := r.call(p, 59, r.str(p, scratch, "/bin/swap"), 0, 0); e != 0 {
		t.Fatalf("execve = %d", e)
	}
	if !g.swapped.Load() {
		t.Fatal("the file was never swapped")
	}
	if u := r.call(p, nrGeteuid); u != 2000 {
		t.Errorf("euid = %d after running a plain program whose path was swapped, want 2000", u)
	}
}

// iovFile holds two iovecs: 16 bytes at regsVA, and 16 at a program's text.
func iovFile() []byte {
	b := make([]byte, 4096)
	for i, v := range []uint64{regsVA, 16, 0x400000, 16} {
		le.PutUint64(b[8*i:], v)
	}
	return b
}

// TestBUG0272MemoryAsAllowed: process_vm_readv is allowed, then waits (its
// iovecs lie in a mapped file whose read is held) while the target runs a
// set-id program: it must not read that program's memory.
func TestBUG0272MemoryAsAllowed(t *testing.T) {
	r, g := gateRig(t, "etc/iov", 1)
	reader, target := r.user(2000), r.traceable()
	fd := r.call(reader, nrOpen, r.str(reader, scratch, "/etc/iov"), 0)
	va := r.call(reader, 9, 0, 4096, 1, 2, uint64(fd), 0) // PROT_READ, MAP_PRIVATE
	if fd < 0 || va < 0 {
		t.Fatalf("open %d, mmap %d", fd, va)
	}
	r.nu.Inject(proc.Request{TID: reader.TID(), Nr: 310, Args: [6]uint64{uint64(target.PID), uint64(va), 1, uint64(va) + 16, 1}})
	select {
	case <-g.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("process_vm_readv never read its iovecs")
	}
	if e := r.call(target, 59, r.str(target, scratch, "/bin/setid"), 0, 0); e != 0 {
		t.Fatalf("execve = %d", e)
	}
	close(g.release)
	if n := r.await(reader.TID()); n >= 0 {
		t.Errorf("a user read %d bytes of a set-id program's memory", n)
	}
}
