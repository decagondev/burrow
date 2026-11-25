//go:build burrow

// pagecache.go - the page cache's place in the kernel (W33-S01): one cache
// for every ext2 and FAT volume, in frames from the nucleus; it grows while
// more than a quarter of RAM is free (cacheLowDivisor), and a program's page
// that finds no frame gets one from it first (reclaimNucleus), so programs
// never have less memory than before it; the syncer trims it back to the
// low mark (syncer.go). S04 replaces the quarter with real pressure.
// Never caches tarfs (the initrd is in memory) or memfs. Docs:
// docs/04-plan/waves/WAVE-33-file-cache.md.
package main

import (
	"burrow/kernel/arch/amd64"
	"burrow/kernel/klog"
	"burrow/kernel/pagecache"
)

// cacheLowDivisor: the cache grows only while more than RAM/cacheLowDivisor
// is free.
const cacheLowDivisor = 4

// reclaimBatchPages: what a program's failed allocation asks the cache for.
const reclaimBatchPages = 64

// newPageCache is the kernel's page cache.
func newPageCache(log *klog.Logger) *pagecache.Cache {
	total, _ := amd64.Nucleus{}.MemInfo()
	low := total / cacheLowDivisor
	log.Infof("page cache: grows while more than %d MiB of %d MiB is free", low>>20, total>>20)
	return pagecache.New(amd64.Nucleus{}, low)
}

// reclaimNucleus is the nucleus for user processes: a page allocation that
// finds no frame asks the page cache for some and tries again.
type reclaimNucleus struct {
	amd64.Nucleus
	cache *pagecache.Cache
}

func (n reclaimNucleus) PageAlloc() (uint64, error) {
	for {
		pa, err := n.Nucleus.PageAlloc()
		if err == nil || n.cache == nil || n.cache.Reclaim(reclaimBatchPages) == 0 {
			return pa, err
		}
	}
}

// cacheable is a volume that reads through the page cache (ext2, FAT).
type cacheable interface{ UseCache(*pagecache.Cache) }

// useCache puts v's files in the page cache, before v is mounted.
func (k *kernel) useCache(v volume) {
	if c, ok := v.fsys.(cacheable); ok && k.cache != nil {
		c.UseCache(k.cache)
	}
}
