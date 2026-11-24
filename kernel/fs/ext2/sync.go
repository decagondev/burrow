package ext2

// sync.go - writing out what a writable mount holds back (R-11): Sync
// writes the changed bitmaps, the group descriptors and the superblock and
// flushes the disk, once for any number of operations since the last one.
// The kernel calls it for sync, syncfs, fsync and fdatasync, before a
// restart or a power-off, and every few seconds (vfs.Sync). Never writes
// on a read-only mount. Docs: docs/living/RISKS.md R-11, ADR-0010.

// Sync writes what operations since the last Sync left in memory, and
// flushes the disk; with nothing pending it does nothing.
func (f *FS) Sync() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.pending || !f.Writable() {
		return nil
	}
	return f.commit()
}
