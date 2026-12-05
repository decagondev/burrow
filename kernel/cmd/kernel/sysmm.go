//go:build burrow

package main

// sysmm.go - /sys/kernel/mm (W44-S03): what HotSpot reads at start to pick
// its page sizes. Transparent huge pages say "never" (Burrow maps 4 KiB
// pages only; MADV_HUGEPAGE is taken and changes nothing), the PMD size is
// x86-64's 2 MiB, and hugepages/ is empty: no hugetlbfs sizes. Read-only
// like the rest of /sys (sysfs.go); never a promise of a page size Burrow
// does not map. Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S03).

import (
	"time"

	"burrow/kernel/fs/memfs"
)

// sysMMFiles are Linux's files with THP disabled, as their contents read.
var sysMMFiles = map[string]string{
	"kernel/mm/transparent_hugepage/enabled":        "always madvise [never]\n",
	"kernel/mm/transparent_hugepage/defrag":         "always defer defer+madvise madvise [never]\n",
	"kernel/mm/transparent_hugepage/shmem_enabled":  "always within_size advise [never] deny force\n",
	"kernel/mm/transparent_hugepage/hpage_pmd_size": "2097152\n",
}

// addSysMM writes /sys/kernel/mm's files into m.
func addSysMM(m *memfs.FS, now time.Time) error {
	for _, dir := range []string{"kernel/mm/transparent_hugepage", "kernel/mm/hugepages"} {
		if err := m.MkdirAll(dir, 0o755, now); err != nil {
			return err
		}
	}
	for name, text := range sysMMFiles {
		if err := m.WriteFile(name, []byte(text), 0o644, now); err != nil {
			return err
		}
	}
	return nil
}
