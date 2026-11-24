package vfs

// sync.go - writing out what mounted file systems hold back (R-11): a
// file system that keeps writes in memory until asked (ext2's bitmaps,
// group descriptors and superblock) is a Syncer, and VFS.Sync asks every
// one in the mount table. Called for sync(2), syncfs and fsync, before a
// restart or a power-off, and on a timer (cmd/kernel/syncer.go). Never
// holds the table's lock while a file system writes.

// Syncer is a file system with writes to send to its disk.
type Syncer interface {
	Sync() error
}

// Sync syncs every mounted Syncer and returns the first error.
func (v *VFS) Sync() error {
	v.mu.RLock()
	var syncers []Syncer
	for _, m := range v.mounts {
		if s, ok := m.fsys.(Syncer); ok {
			syncers = append(syncers, s)
		}
	}
	v.mu.RUnlock()
	var first error
	for _, s := range syncers {
		if err := s.Sync(); err != nil && first == nil {
			first = err
		}
	}
	return first
}
