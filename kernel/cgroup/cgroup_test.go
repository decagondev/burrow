package cgroup

// cgroup_test.go - W39-S04: the tree's rules, hierarchical charges and the
// file system (fstest.TestFS).

import (
	"errors"
	"io/fs"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"
)

func read(t *testing.T, f FS, name string) string {
	t.Helper()
	b, err := fs.ReadFile(f, name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return string(b)
}

func TestRules(t *testing.T) {
	tr := New()
	root := tr.Root()
	a, err := tr.Mkdir(root, "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Mkdir(root, "a"); !errors.Is(err, syscall.EEXIST) {
		t.Errorf("mkdir again = %v", err)
	}
	if _, err := tr.Mkdir(a, "pids.x"); !errors.Is(err, syscall.EINVAL) {
		t.Errorf("a controller's name = %v", err)
	}
	b, _ := tr.Mkdir(a, "b")
	if err := tr.Move(7, nil, a); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetSubtree(root, "+pids +memory"); err != nil {
		t.Fatalf("the root enables = %v", err)
	}
	if err := tr.SetSubtree(a, "+memory"); !errors.Is(err, syscall.EBUSY) {
		t.Errorf("enabling memory with processes in a = %v, want EBUSY (no internal processes)", err)
	}
	if err := tr.SetSubtree(a, "+pids"); err != nil {
		t.Errorf("pids is a threaded controller, allowed: %v", err)
	}
	tr.SetSubtree(a, "-pids")
	tr.Move(7, a, b)
	if err := tr.SetSubtree(a, "+memory"); err != nil {
		t.Errorf("enabling once the process moved = %v", err)
	}
	if err := tr.SetSubtree(a, "+cpu"); !errors.Is(err, syscall.ENOENT) {
		t.Errorf("a controller a was not given = %v", err)
	}
	if err := tr.Move(8, nil, a); !errors.Is(err, syscall.EBUSY) {
		t.Errorf("a process into a group that enables = %v", err)
	}
	if err := tr.Rmdir(a); !errors.Is(err, syscall.EBUSY) {
		t.Errorf("rmdir with children = %v", err)
	}
	if got := b.Rel(a); got != "/b" {
		t.Errorf("Rel = %q", got)
	}
	if got := b.Path(); got != "/a/b" {
		t.Errorf("Path = %q", got)
	}
}

func TestCharges(t *testing.T) {
	tr := New()
	tr.SetSubtree(tr.Root(), "+pids +memory")
	a, _ := tr.Mkdir(tr.Root(), "a")
	tr.SetSubtree(a, "+pids +memory")
	b, _ := tr.Mkdir(a, "b")
	tr.SetPidsMax(a, 3)
	for i := 0; i < 3; i++ {
		if err := tr.ChargePids(b, 1); err != nil {
			t.Fatalf("task %d: %v", i, err)
		}
	}
	if err := tr.ChargePids(b, 1); !errors.Is(err, syscall.EAGAIN) {
		t.Errorf("a fourth task below a's pids.max = %v", err)
	}
	if s := a.Stats(); s.Pids != 3 || s.PidsEvents != 1 {
		t.Errorf("a's stats %+v", s)
	}
	tr.UnchargePids(b, 1)
	tr.SetMemMax(b, 8192)
	tr.SetMemHigh(b, 4096)
	if !tr.ChargeMem(b, 4096) || !tr.ChargeMem(b, 4096) {
		t.Fatal("charges within memory.max refused")
	}
	if tr.ChargeMem(b, 4096) {
		t.Error("a charge past memory.max taken")
	}
	tr.UnchargeMem(b, 4096)
	if s := b.Stats(); s.Mem != 4096 || s.MemPeak != 8192 || s.Events.Max != 1 || s.Events.High != 1 {
		t.Errorf("b's stats %+v", s)
	}
	if s := a.Stats(); s.Mem != 4096 {
		t.Errorf("a counts b's: %d", s.Mem)
	}
}

func TestFiles(t *testing.T) {
	tr := New()
	f := FS{Tree: tr, Base: tr.Root()}
	if err := f.Mkdir("jail", 0o755, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if h, err := f.Control(tr.Root(), "cgroup.subtree_control", "+memory +pids\n"); !h || err != nil {
		t.Fatalf("subtree_control: %v", err)
	}
	g, _ := tr.Lookup(tr.Root(), "jail")
	if _, err := f.Control(g, "memory.max", "64M"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, f, "jail/memory.max"); got != "67108864\n" {
		t.Errorf("memory.max = %q", got)
	}
	if got := read(t, f, "cgroup.subtree_control"); got != "memory pids\n" {
		t.Errorf("subtree_control = %q", got)
	}
	if _, err := fs.Stat(f, "jail/cpu.max"); err == nil {
		t.Errorf("cpu's files without cpu enabled")
	}
	if !strings.Contains(read(t, f, "jail/memory.events"), "oom_kill 0") {
		t.Errorf("memory.events")
	}
	if err := fstest.TestFS(f, "jail", "jail/pids.max", "cgroup.procs"); err != nil {
		t.Error(err)
	}
	if err := f.Remove("jail"); err != nil {
		t.Errorf("rmdir = %v", err)
	}
}
