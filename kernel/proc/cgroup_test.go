package proc_test

// cgroup_test.go - W39-S04: cgroup2 files written by processes: a group
// made and a process moved into it, pids.max refusing a fork, cgroup.kill,
// rmdir refused while populated (PIT-164's counts back at their start).

import (
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"io/fs"

	"burrow/kernel/cgroup"
	"burrow/kernel/proc"
)

func cgRig(t *testing.T) (*rig, *proc.Process) {
	r, v := vfsRig(t)
	files := r.sys.Cgroups()
	if err := v.Mount("sys/fs/cgroup", cgroup.FS{Tree: files, Base: files.Root()}, "cgroup2"); err != nil {
		t.Fatal(err)
	}
	return r, r.spawn()
}

func itoa(n int) string { return strconv.Itoa(n) }

func sleepMs(n int) { time.Sleep(time.Duration(n) * time.Millisecond) }

// echo writes text to path as p, as a shell's echo does; the write's answer.
func (r *rig) echo(p *proc.Process, path, text string) int64 {
	fd := r.call(p, nrOpen, r.str(p, scratch, path), oWRONLY|0o1000) // O_TRUNC
	if fd < 0 {
		return fd
	}
	defer r.call(p, nrClose, uint64(fd))
	r.put(p, scratch+1024, []byte(text))
	return r.call(p, 1, uint64(fd), scratch+1024, uint64(len(text)))
}

// cat is path's text as p reads it.
func (r *rig) cat(p *proc.Process, path string) string {
	fd := r.call(p, nrOpen, r.str(p, scratch, path), 0)
	if fd < 0 {
		return ""
	}
	defer r.call(p, nrClose, uint64(fd))
	n := r.call(p, 0, uint64(fd), scratch+2048, 512)
	if n <= 0 {
		return ""
	}
	return string(read(p, scratch+2048, int(n)))
}

func TestCgroupPidsAndKill(t *testing.T) {
	r, p := cgRig(t)
	const cg = "/sys/fs/cgroup"
	if e := r.call(p, nrMkdir, r.str(p, scratch, cg+"/a"), 0o755); e != 0 {
		t.Fatalf("mkdir a = %d", e)
	}
	if n := r.echo(p, cg+"/cgroup.subtree_control", "+pids +memory"); n < 0 {
		t.Fatalf("subtree_control = %d", n)
	}
	if n := r.echo(p, cg+"/a/pids.max", "2"); n < 0 {
		t.Fatalf("pids.max = %d", n)
	}
	if n := r.echo(p, cg+"/a/cgroup.procs", "0"); n < 0 {
		t.Fatalf("cgroup.procs = %d", n)
	}
	if got := strings.TrimSpace(r.cat(p, cg+"/a/cgroup.procs")); got != itoa(p.PID) {
		t.Errorf("a's cgroup.procs = %q, want %d", got, p.PID)
	}
	if got := r.cat(p, cg+"/a/pids.current"); got != "1\n" {
		t.Errorf("pids.current = %q", got)
	}
	if got := r.call(p, nrFork); got <= 0 {
		t.Fatalf("a fork within pids.max = %d", got)
	}
	if got := r.call(p, nrFork); got != -int64(syscall.EAGAIN) {
		t.Errorf("a fork past pids.max = %d, want EAGAIN", got)
	}
	if !strings.Contains(r.cat(p, cg+"/a/pids.events"), "max 1") {
		t.Errorf("pids.events = %q", r.cat(p, cg+"/a/pids.events"))
	}
	if e := r.call(p, 84, r.str(p, scratch, cg+"/a")); e != -int64(syscall.EBUSY) { // rmdir
		t.Errorf("rmdir of a populated group = %d, want EBUSY", e)
	}
	o := r.spawn() // outside the group: it kills the group
	if n := r.echo(o, cg+"/a/cgroup.kill", "1"); n < 0 {
		t.Fatalf("cgroup.kill = %d", n)
	}
	for i := 0; i < 200 && r.cat(o, cg+"/a/pids.current") != "0\n"; i++ {
		sleepMs(5)
	}
	if got := r.cat(o, cg+"/a/pids.current"); got != "0\n" {
		t.Errorf("pids.current after cgroup.kill = %q, want 0", got)
	}
	if e := r.call(o, 84, r.str(o, scratch, cg+"/a")); e != 0 {
		t.Errorf("rmdir once empty = %d", e)
	}
}

func TestCgroupNoInternalProcesses(t *testing.T) {
	r, p := cgRig(t)
	const cg = "/sys/fs/cgroup"
	r.call(p, nrMkdir, r.str(p, scratch, cg+"/b"), 0o755)
	r.call(p, nrMkdir, r.str(p, scratch, cg+"/b/c"), 0o755)
	r.echo(p, cg+"/cgroup.subtree_control", "+pids +memory")
	r.echo(p, cg+"/b/cgroup.procs", "0")
	if n := r.echo(p, cg+"/b/cgroup.subtree_control", "+memory"); n != -int64(syscall.EBUSY) {
		t.Errorf("enabling with a process in b = %d, want EBUSY", n)
	}
	r.echo(p, cg+"/b/c/cgroup.procs", "0")
	if n := r.echo(p, cg+"/b/cgroup.subtree_control", "+memory +pids"); n < 0 {
		t.Errorf("enabling once it moved down = %d", n)
	}
	u := r.user(1000)
	if n := r.echo(u, cg+"/b/c/pids.max", "5"); n != -int64(syscall.EACCES) {
		t.Errorf("a user's write = %d, want EACCES", n)
	}
}

func TestCgroupNamespace(t *testing.T) {
	r, p := cgRig(t)
	r.sys.AddFSType("cgroup2", func(_, _ string, by *proc.Process) (fs.FS, error) { return by.CgroupFS(), nil })
	const cg = "/sys/fs/cgroup"
	r.echo(p, cg+"/cgroup.subtree_control", "+pids")
	r.call(p, nrMkdir, r.str(p, scratch, cg+"/a"), 0o755)
	r.echo(p, cg+"/a/cgroup.procs", "0")
	if e := r.call(p, nrUnshare, 0x02000000|newNS); e != 0 { // CLONE_NEWCGROUP | CLONE_NEWNS
		t.Fatalf("unshare(CLONE_NEWCGROUP) = %d", e)
	}
	r.call(p, nrMkdir, r.str(p, scratch, "/tmp/cg"), 0o755)
	if e := r.mount(p, "none", "/tmp/cg", "cgroup2", 0); e != 0 {
		t.Fatalf("mount cgroup2 = %d", e)
	}
	if got := r.cat(p, "/tmp/cg/pids.max"); got != "max\n" {
		t.Errorf("the namespace's root is a: pids.max = %q", got)
	}
	if e := r.call(p, nrStat, r.str(p, scratch, "/tmp/cg/a"), scratch+256); e != -int64(syscall.ENOENT) {
		t.Errorf("a is the root, not below it: stat = %d", e)
	}
}

// BUG-0147: a process that ends with threads still running gives back
// every thread's pid, not one: each `jail exec` (a Go program) used to
// leave its threads counted in the jail's pids.current until forks failed.
func TestBug0147ExitUnchargesEveryThread(t *testing.T) {
	r, p := cgRig(t)
	const cg = "/sys/fs/cgroup"
	r.call(p, nrMkdir, r.str(p, scratch, cg+"/a"), 0o755)
	r.echo(p, cg+"/cgroup.subtree_control", "+pids")
	if n := r.echo(p, cg+"/a/cgroup.procs", "0"); n < 0 {
		t.Fatalf("cgroup.procs = %d", n)
	}
	r.spawnThread(p, scratch+0x800, 0, 0, 0)
	r.spawnThread(p, scratch+0xc00, 0, 0, 0)
	o := r.spawn()
	if got := r.cat(o, cg+"/a/pids.current"); got != "3\n" {
		t.Fatalf("pids.current with two threads = %q, want 3", got)
	}
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 231, Args: [6]uint64{0}}) // exit_group
	p.Wait()
	if got := r.cat(o, cg+"/a/pids.current"); got != "0\n" {
		t.Errorf("pids.current after exit_group = %q, want 0", got)
	}
}
