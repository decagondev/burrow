package procfs

// dotnet_test.go - what .NET's System.Diagnostics.Process reads (W48-S04):
// VmData and VmStk in status (PrivateMemorySize64), and a thread's own
// start time in task/<tid>/stat (ProcessThread.StartTime).

import (
	"strings"
	"testing"
	"time"
)

func TestStatusMemoryAndThreadStartW48(t *testing.T) {
	src := newFake()
	p := src.procs[7]
	p.DataBytes, p.StackBytes = 3<<20, 132<<10
	p.Tasks = append([]Task(nil), p.Tasks...)
	p.Tasks[1].Start = 90 * time.Second // started long after its process (1.5 s)
	src.procs[7] = p
	f := New(src, Static{CPUs: 4, Boot: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)})
	s := read(t, f, "7/status")
	for _, want := range []string{"\nVmData:\t    3072 kB\n", "\nVmStk:\t     132 kB\n", "\nVmSwap:\t       0 kB\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("status lacks %q:\n%s", want, s)
		}
	}
	if got := strings.Fields(read(t, f, "7/task/9/stat"))[21]; got != "9000" {
		t.Errorf("task 9's starttime = %s ticks, want 9000 (its own 90 s)", got)
	}
	if got := strings.Fields(read(t, f, "7/task/7/stat"))[21]; got != "150" {
		t.Errorf("task 7's starttime = %s ticks, want 150 (the process's 1.5 s: no start of its own)", got)
	}
}
