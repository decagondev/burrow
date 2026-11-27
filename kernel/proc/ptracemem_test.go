package proc_test

// ptracemem_test.go - BUG-0123: gdb reads and writes a thread's memory
// through /proc/<pid>/task/<tid>/mem, which W35-S02 left out: every
// breakpoint failed ("Cannot access memory") on Burrow. Each thread's mem is
// the process's; a tid that is not one of the process's threads is ENOENT,
// and procfs lists mem in every task directory.

import (
	"strconv"
	"testing"

	"burrow/kernel/procfs"
)

func TestTaskMemBug0123(t *testing.T) {
	r, v := vfsRig(t)
	v.Mount("proc", procfs.New(r.sys, procfs.Static{CPUs: 1}), "proc")
	tracer, target := r.spawn(), r.spawn()
	stack := uint64(scratch + 0x8000)
	tid := r.call(target, 56, 0x100|0x200|0x400|0x800|0x10000|0x40000, stack, 0, 0, 0) // a second thread
	if tid <= 0 {
		t.Fatalf("clone = %d", tid)
	}
	r.put(target, scratch+8192, []byte("task mem"))
	base := "/proc/" + strconv.Itoa(target.PID) + "/task/"
	for _, who := range []int64{int64(target.PID), tid} {
		name := base + strconv.FormatInt(who, 10) + "/mem"
		fd := r.call(tracer, 257, uint64(0xFFFFFFFFFFFFFF9C), r.str(tracer, scratch, name), 2)
		if fd < 0 {
			t.Errorf("open %s = %d", name, fd)
			continue
		}
		if n := r.call(tracer, 17, uint64(fd), regsVA, 8, scratch+8192); n != 8 || string(read(tracer, regsVA, 8)) != "task mem" {
			t.Errorf("pread %s = %d %q", name, n, read(tracer, regsVA, 8))
		}
		r.call(tracer, 3, uint64(fd))
	}
	other := r.spawn()
	name := base + strconv.Itoa(other.PID) + "/mem" // a thread of another process
	if e := r.call(tracer, 257, uint64(0xFFFFFFFFFFFFFF9C), r.str(tracer, scratch, name), 0); e != -2 {
		t.Errorf("open %s = %d, want -ENOENT", name, e)
	}
	stat := base + strconv.FormatInt(tid, 10) + "/mem"
	if e := r.call(tracer, 262, uint64(0xFFFFFFFFFFFFFF9C), r.str(tracer, scratch, stat), regsVA, 0); e != 0 { // newfstatat
		t.Errorf("stat %s = %d: procfs does not list it", stat, e)
	}
}
