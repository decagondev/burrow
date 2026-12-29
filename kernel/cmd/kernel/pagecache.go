//go:build burrow

// pagecache.go - the page cache's place in the kernel (W33-S01, S04): one
// cache for every ext2 and FAT volume, in frames from the nucleus. It takes
// whatever memory is free above a low mark (cacheLowBytes: room for the Go
// kernel's own heap above the nucleus's reserve) and gives it back: a
// program's page that finds no frame gets one from it first
// (reclaimNucleus), so the out-of-memory killer comes only once the cache
// has nothing left; and every watchInterval a watcher trims it back above
// the mark when the Go heap, which grows from the same frames through the
// nucleus's fault path and cannot ask, has eaten into it.
// Never caches tarfs (the initrd is in memory) or memfs. Docs:
// docs/04-plan/waves/WAVE-33-file-cache.md.
package main

import (
	"time"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/fs/ntfs"
	"burrow/kernel/klog"
	"burrow/kernel/pagecache"
)

// The low mark: RAM/cacheLowDivisor, or the nucleus's reserve for the
// kernel (a sixteenth of RAM, at least 32 MiB: user_reserve_frames) plus
// cacheHeadroomBytes for the Go heap's growth between two looks, whichever
// is more.
const (
	cacheLowDivisor     = 8
	nucleusReserveMin   = 32 << 20
	nucleusReserveShare = 16
	cacheHeadroomBytes  = 64 << 20
	watchInterval       = 250 * time.Millisecond
)

// cacheLowBytes is the free memory the cache leaves alone on a machine of
// total bytes.
func cacheLowBytes(total uint64) uint64 {
	reserve := max(total/nucleusReserveShare, nucleusReserveMin)
	return max(total/cacheLowDivisor, reserve+cacheHeadroomBytes)
}

// reclaimBatchPages: what a program's failed allocation asks the cache for.
const reclaimBatchPages = 64

// newPageCache is the kernel's page cache.
func newPageCache(log *klog.Logger) *pagecache.Cache {
	total, _ := amd64.Nucleus{}.MemInfo()
	low := cacheLowBytes(total)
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

// watchMemory trims the cache back above its low mark whenever free memory
// has fallen under it (S04): for ever, every watchInterval.
func (k *kernel) watchMemory() {
	for range time.Tick(watchInterval) {
		k.cache.Trim()
	}
}

// cacheable is a volume that reads through the page cache (ext2, FAT, exFAT, NTFS).
type cacheable interface{ UseCache(*pagecache.Cache) }

// useCache puts v's files in the page cache, and its complaints in the
// log, before v is mounted.
func (k *kernel) useCache(v volume) {
	if c, ok := v.fsys.(cacheable); ok && k.cache != nil {
		c.UseCache(k.cache)
	}
	if f, ok := v.fsys.(*ntfs.FS); ok { // W56-S04: why a file is refused
		f.Warn = func(msg string) { k.log.With("ntfs").Warnf("%q: %s", f.Label, msg) }
	}
}
