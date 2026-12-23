package proc_test

// quickshare_test.go - W55-S02: pages the nucleus fills by itself are the
// process's as if Go had filled them, and it fills only what Go would,
// whatever happens to the areas, the limits or the lock meanwhile.

import (
	"strconv"
	"strings"
	"sync"
	"testing"

	"burrow/kernel/cgroup"
	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

const (
	shareVA = 0x700000
	page    = uint64(proc.PageSize)
)

func shareMem(t *testing.T, pages uint64) (*proctest.Quick, *proc.Mem) {
	t.Helper()
	nu := proctest.NewQuick()
	m, err := proc.NewMem(nu)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Reserve(shareVA, pages*page, proc.ProtWrite, false); err != nil {
		t.Fatal(err)
	}
	return nu, m
}

// allBack ends m and checks that every frame came back, the share's too.
func allBack(t *testing.T, nu *proctest.Quick, m *proc.Mem) {
	t.Helper()
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if n := nu.FramesInUse(); n != 0 {
		t.Errorf("%d frames left after Close", n)
	}
}

func TestQuickTouchIsMems(t *testing.T) {
	nu, m := shareMem(t, 8)
	if !nu.Touch(m.Space(), shareVA+page+5, true) || !nu.Touch(m.Space(), shareVA+3*page, false) {
		t.Fatal("a touch of plain anonymous memory was not filled")
	}
	pa, _ := nu.PA(m.Space(), shareVA+page)
	nu.Frame(pa)[5] = 7 // the program's write
	if got := m.Pages(); len(got) != 2 || got[0] != shareVA+page || got[1] != shareVA+3*page {
		t.Errorf("Pages = %#x", got)
	}
	b := make([]byte, 6)
	if err := m.CopyIn(shareVA+page, b); err != nil || b[5] != 7 || b[0] != 0 {
		t.Errorf("CopyIn = %v, %v", b, err)
	}
	before := nu.FramesInUse()
	m.Unmap(shareVA, 2*page)
	if nu.FramesInUse() != before-1 || nu.Touch(m.Space(), shareVA+page, true) {
		t.Error("unmapped memory kept its frame, or is still filled")
	}
	allBack(t, nu, m)
}

func TestQuickFollowsAreas(t *testing.T) {
	nu, m := shareMem(t, 16)
	touch := func(i uint64, write bool) bool { return nu.Touch(m.Space(), shareVA+i*page, write) }
	m.Protect(shareVA, 4*page, 0, false) // read only
	if touch(0, true) || !touch(0, false) {
		t.Error("read-only memory: a write was filled, or a read was not")
	}
	m.Protect(shareVA, 4*page, 0, true) // PROT_NONE
	if touch(1, false) || touch(1, true) {
		t.Error("PROT_NONE memory was filled")
	}
	m.Protect(shareVA, 4*page, proc.ProtWrite, false)
	if !touch(1, true) {
		t.Error("memory writable again was not filled")
	}
	m.Unmap(shareVA+8*page, page) // a hole: both sides still fill, once asked about
	m.FaultIn(shareVA+12*page, true)
	if !touch(6, true) || touch(8, true) || !touch(14, true) {
		t.Error("round a hole: a side was not filled, or the hole was")
	}
	m.ReserveFile(shareVA+4*page, page, proc.ProtWrite, false, strings.NewReader("file"), 0)
	if touch(4, false) {
		t.Error("a file's page was filled with zeros")
	}
	allBack(t, nu, m)
}

func TestQuickNotInGosTurn(t *testing.T) {
	nu, m := shareMem(t, 4)
	unlock := proc.LockMem(m)
	if nu.Touch(m.Space(), shareVA, true) {
		t.Error("filled while Go held the memory's lock")
	}
	unlock()
	if !nu.Touch(m.Space(), shareVA, true) {
		t.Error("not filled after it")
	}
	allBack(t, nu, m)
}

func TestQuickLogFull(t *testing.T) {
	nu, m := shareMem(t, 300)
	filled := uint64(0)
	for nu.Touch(m.Space(), shareVA+filled*page, true) {
		filled++
	}
	if filled != 256 {
		t.Fatalf("filled %d pages before the log was full, want 256", filled)
	}
	if m.FaultIn(shareVA+filled*page, true) != proc.FaultResume || uint64(len(m.Pages())) <= filled {
		t.Error("the touch Go was asked for did not read the log")
	}
	if !nu.Touch(m.Space(), shareVA+290*page, true) {
		t.Error("not filled once the log was read")
	}
	allBack(t, nu, m)
}

func TestQuickPagesFork(t *testing.T) {
	nu, m := shareMem(t, 4)
	nu.Touch(m.Space(), shareVA, true)
	pa, _ := nu.PA(m.Space(), shareVA)
	nu.Frame(pa)[0] = 9
	c, err := m.Clone()
	if err != nil {
		t.Fatal(err)
	}
	b := []byte{0}
	if c.CopyIn(shareVA, b); b[0] != 9 {
		t.Error("the child does not see a page the nucleus filled")
	}
	if prot, _ := nu.Prot(m.Space(), shareVA); prot&proc.ProtWrite != 0 {
		t.Error("the parent still writes the shared page")
	}
	if nu.Shared(c.Space()) {
		t.Error("the child has a share before it touched anything")
	}
	c.FaultIn(shareVA+page, true)
	if !nu.Touch(c.Space(), shareVA+3*page, true) {
		t.Error("the child's own touch was not filled")
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	allBack(t, nu, m)
}

// A process without a limit is charged for what the nucleus filled as soon
// as anybody looks; one with a limit asks for each page.
func TestQuickCgroup(t *testing.T) {
	nu := proctest.NewQuick()
	r, v := vfsRigOn(t, nu, nu.Fake)
	files := r.sys.Cgroups()
	if err := v.Mount("sys/fs/cgroup", cgroup.FS{Tree: files, Base: files.Root()}, "cgroup2"); err != nil {
		t.Fatal(err)
	}
	p := r.spawn()
	const g = "/sys/fs/cgroup/g"
	r.call(p, nrMkdir, r.str(p, scratch, g), 0o755)
	r.echo(p, "/sys/fs/cgroup/cgroup.subtree_control", "+memory")
	if n := r.echo(p, g+"/cgroup.procs", "0"); n < 0 {
		t.Fatal("cgroup.procs:", n)
	}
	mem, as := p.Mem(), p.Mem().Space()
	mem.Reserve(shareVA, 64*page, proc.ProtWrite, false)
	current := func() int { n, _ := strconv.Atoi(strings.TrimSpace(r.cat(p, g+"/memory.current"))); return n }
	before := current()
	for i := uint64(0); i < 32; i += 2 {
		if !nu.Touch(as, shareVA+i*page, true) {
			t.Fatal("not filled in a group without a limit")
		}
	}
	if d := current() - before; d != 16*int(page) {
		t.Errorf("memory.current rose by %d for 16 pages", d)
	}
	r.echo(p, g+"/memory.max", "1M")
	if mem.FaultIn(shareVA+33*page, true); nu.Touch(as, shareVA+40*page, true) {
		t.Error("filled past the group's limit's eyes")
	}
	r.echo(p, g+"/memory.max", "max")
	if mem.FaultIn(shareVA+50*page, true); !nu.Touch(as, shareVA+55*page, true) {
		t.Error("not filled after the limit went")
	}
	group, _ := files.Lookup(files.Root(), "g")
	files.SetMemMax(group, 1<<20) // nobody told: the next reading of the log finds it
	if current(); nu.Touch(as, shareVA+60*page, true) {
		t.Error("filled after the log was read under a limit")
	}
}

// Touches on other CPUs while Go maps and unmaps: no page has two frames
// (readQuickLogLocked would panic, Map would refuse) and none is lost.
func TestQuickTouchesBesideUnmap(t *testing.T) {
	nu, m := shareMem(t, 32)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for w := uint64(0); w < 3; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := w; ; i += 7 {
				select {
				case <-stop:
					return
				default:
				}
				if va := shareVA + i%32*page; !nu.Touch(m.Space(), va, true) {
					m.FaultIn(va, true)
				}
			}
		}()
	}
	for i := uint64(0); i < 2000; i++ {
		lo := shareVA + i%24*page
		if err := m.Unmap(lo, 8*page); err != nil {
			t.Error(err)
			break
		}
		m.Reserve(lo, 8*page, proc.ProtWrite, false)
	}
	close(stop)
	wg.Wait()
	allBack(t, nu, m)
}
