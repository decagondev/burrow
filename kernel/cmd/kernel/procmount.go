//go:build burrow

package main

// procmount.go - /proc (W23-S01): kernel/procfs over the process table,
// mounted once the System exists, with the CPU as CPUID describes it. Never
// mounted before the processes it lists. Docs: WAVE-23-proc-virtio.md.

import (
	"os"
	"runtime"
	"strings"
	"time"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/cgroup"
	"burrow/kernel/klog"
	"burrow/kernel/procfs"
)

func (k *kernel) mountProc(log *klog.Logger) {
	st := procfs.Static{CPU: procfs.DecodeCPU(amd64.CPUID), CPUs: runtime.NumCPU(), Boot: time.Now(),
		Partitions: blockTree.Partitions, Diskstats: blockTree.Diskstats, // W42-S06, W47-S01
		Cmdline: strings.Join(os.Args[1:], " ")} // W48-S05
	if err := k.fs.Mount("proc", procfs.New(k.procs, st), "proc"); err != nil {
		log.Errorf("/proc: %v", err)
		return
	}
	log.Infof("/proc mounted: %d CPUs, %s", st.CPUs, st.CPU.Name)
	k.addFSTypes(st, sysFS) // W39-S01: mount(2)
	cg := k.procs.Cgroups() // W39-S04: cgroup v2 at /sys/fs/cgroup
	if err := k.fs.Mount("sys/fs/cgroup", cgroup.FS{Tree: cg, Base: cg.Root()}, "cgroup2"); err != nil {
		log.Errorf("/sys/fs/cgroup: %v", err)
	}
}
