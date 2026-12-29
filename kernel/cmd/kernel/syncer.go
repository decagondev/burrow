//go:build burrow

// syncer.go - the file tree written out every few seconds (R-11): ext2
// holds its bitmaps, group descriptors and superblock until a sync
// (fs/ext2/sync.go), so a crash or a pulled stick loses at most this long
// of them, and e2fsck mends the rest (ADR-0010); on a volume with a journal
// (W57-S05) it loses that long and nothing needs mending. Also before a restart or a
// power-off. Never panics: a failed sync is logged and tried again.
package main

import "time"

// syncInterval: how long ext2's metadata may wait in memory.
const syncInterval = 5 * time.Second

// syncEvery syncs the file tree every syncInterval, for ever.
func (k *kernel) syncEvery() {
	log := k.log.With("sync")
	for range time.Tick(syncInterval) {
		k.flushBootLog() // W51-S03
		if k.procs != nil {
			if err := k.procs.FlushWrites(); err != nil { // W33-S03: open files' waiting pages first
				log.Warnf("flush: %v", err)
			}
		}
		if err := k.fs.Sync(); err != nil {
			log.Warnf("sync: %v", err)
		}
	}
}

// syncNow writes the file tree out before the machine goes away.
func (k *kernel) syncNow() {
	k.flushBootLog() // W51-S03
	if k.procs != nil {
		if err := k.procs.FlushWrites(); err != nil {
			k.log.With("sync").Warnf("flush: %v", err)
		}
	}
	if err := k.fs.Quiesce(); err != nil {
		k.log.With("sync").Warnf("sync: %v", err)
	}
}
