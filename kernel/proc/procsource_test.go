package proc_test

import (
	"io/fs"
	"strconv"
	"strings"
	"testing"

	"burrow/kernel/procfs"
)

func TestProcSnapshot(t *testing.T) {
	r := newRig(t)
	p, err := r.sys.Spawn("bin/prog", []string{"prog", "-x", "two words"}, []string{"A=1", "HOME=/"})
	if err != nil {
		t.Fatal(err)
	}
	s, ok := r.sys.Process(p.PID)
	s.Full()
	if !ok {
		t.Fatal("no snapshot")
	}
	if s.Comm != "prog" || s.PPID != 1 || s.State != 'R' || s.Threads != 1 || s.Kernel ||
		strings.Join(s.Cmdline, "|") != "prog|-x|two words" || strings.Join(s.Environ, "|") != "A=1|HOME=/" {
		t.Fatalf("snapshot = %+v", s)
	}
	if s.SizeBytes < s.RSSBytes || s.RSSBytes == 0 || len(s.Files) != 3 || s.Files[2].Target != "/dev/console" {
		t.Errorf("size %d rss %d fds %+v", s.SizeBytes, s.RSSBytes, s.Files)
	}
	if s.Exe != "/bin/prog" || s.Cwd != "/" || len(s.Maps) < 2 || s.Maps[0].Name != "/bin/prog" || s.Maps[len(s.Maps)-1].Name != "[stack]" {
		t.Errorf("exe %q cwd %q maps %+v", s.Exe, s.Cwd, s.Maps)
	}
	if init, ok := r.sys.Process(1); !ok || !init.Kernel || init.Comm != "init" || init.State != 'S' {
		t.Errorf("init = %+v", init)
	}
	pids := r.sys.Pids()
	if len(pids) != 2 || pids[0] != 1 || pids[1] != p.PID {
		t.Errorf("pids = %v", pids)
	}
	child := int(r.call(p, 57)) // fork: the same command line
	if c, ok := r.sys.Process(child); !ok || strings.Join(c.Cmdline, "|") != "prog|-x|two words" || c.PPID != p.PID {
		t.Errorf("child = %+v", c)
	}
	if _, ok := r.sys.Process(9999); ok {
		t.Error("a pid nobody has")
	}
}

func TestProcFSOverSystem(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	f := procfs.New(r.sys, procfs.Static{CPUs: 1})
	pid := strconv.Itoa(p.PID)
	b, err := fs.ReadFile(f, pid+"/cmdline")
	if err != nil || string(b) != "/bin/prog\x00" {
		t.Fatalf("cmdline = %q, %v", b, err)
	}
	st, err := fs.ReadFile(f, pid+"/stat")
	if err != nil || !strings.HasPrefix(string(st), pid+" (prog) R 1 "+pid+" "+pid+" 1025 ") {
		t.Fatalf("stat = %q, %v", st, err)
	}
	if v, _ := fs.ReadFile(f, "sys/kernel/osrelease"); !strings.HasPrefix(string(v), "0.") || !strings.HasSuffix(string(v), "\n") {
		t.Errorf("osrelease = %q", v)
	}
}

// BUG-0211: a snapshot gathers the memory map, the sizes and the
// descriptors only when a file that shows them asks (Full): a walk through
// /proc/<pid>/task/<tid>/comm took one snapshot per step, each one a pass
// over every page of the process under its memory's lock.
func TestProcSnapshotIsLazyBUG0211(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	s, ok := r.sys.Process(p.PID)
	if !ok || s.More == nil || s.Maps != nil || s.Files != nil || s.SizeBytes != 0 {
		t.Fatalf("a plain snapshot gathered: more %v maps %d files %d size %d", s.More != nil, len(s.Maps), len(s.Files), s.SizeBytes)
	}
	if s.Full(); s.More != nil || len(s.Maps) == 0 || len(s.Files) == 0 || s.SizeBytes == 0 {
		t.Fatalf("Full left: maps %d files %d size %d", len(s.Maps), len(s.Files), s.SizeBytes)
	}
}

// BUG-0262: /proc/<pid>/fd gathers the descriptors alone (WithFiles), not
// the memory map and sizes as well: a forked child closing what it
// inherited (PulseAudio's autospawn, GLib's spawn) listed /proc/self/fd in
// 90 ms on Burrow, each entry's lookup a pass over every page of a process
// as large as mpv.
func TestProcFilesWithoutMemoryBUG0262(t *testing.T) {
	r := newRig(t)
	p := r.spawn()
	s, _ := r.sys.Process(p.PID)
	if s.WithFiles(); len(s.Files) == 0 || s.Maps != nil || s.SizeBytes != 0 || s.More == nil {
		t.Fatalf("WithFiles gathered: files %d maps %d size %d more %v", len(s.Files), len(s.Maps), s.SizeBytes, s.More != nil)
	}
	if s.Full(); len(s.Maps) == 0 || len(s.Files) == 0 || s.SizeBytes == 0 {
		t.Fatalf("Full after WithFiles left: maps %d files %d size %d", len(s.Maps), len(s.Files), s.SizeBytes)
	}
}
