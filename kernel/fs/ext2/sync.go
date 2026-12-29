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
	switch {
	case f.log != nil && f.stopped.Load() && f.pending: // for ever: these changes are lost
		return f.lost
	case !f.pending || !f.Writable():
		return nil
	}
	return f.commit()
}

// commit writes what Sync held back: the changed bitmaps, the group
// descriptors and the superblock, then flushes the disk. f.mu is held.
func (f *FS) commit() error {
	if err := f.writeGroups(); err != nil {
		return err
	}
	le.PutUint32(f.super[sWtime:], f.stamp().s)
	sealSuper(f.super)
	if err := f.putMeta(f.super, superOffset); err != nil {
		return err
	}
	if f.log != nil {
		if err := f.stop(f.commitLog()); err != nil {
			return err
		}
	} else if err := f.disk.Flush(); err != nil {
		return err
	}
	f.pending = false
	return nil
}
