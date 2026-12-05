//go:build burrow

package main

// syscpu.go - /sys/devices/system/cpu and node (W44-S04): kernel/syscpu's
// files for the CPUs online, their caches from CPUID, one node. Read-only
// like the rest of /sys (sysfs.go); written once at boot, never changed.
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S04).

import (
	"runtime"
	"time"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/fs/memfs"
	"burrow/kernel/syscpu"
)

// addSysCPU writes the CPU and node files into m.
func addSysCPU(m *memfs.FS, now time.Time) error {
	dirs, files := syscpu.Tree(runtime.NumCPU(), syscpu.Caches(amd64.CPUID))
	for _, dir := range dirs {
		if err := m.MkdirAll(dir, 0o755, now); err != nil {
			return err
		}
	}
	for name, text := range files {
		if err := m.WriteFile(name, []byte(text), 0o444, now); err != nil {
			return err
		}
	}
	return nil
}
