package vfs

// sync.go - writing out what mounted file systems hold back (R-11): a
// file system that keeps writes in memory until asked (ext2's bitmaps,
// group descriptors and superblock) is a Syncer, and VFS.Sync asks every
// one in the mount table. Called for sync(2) and syncfs, before a
// restart or a power-off, and on a timer (cmd/kernel/syncer.go). Never
// holds the table's lock while a file system writes.

// Syncer is a file system with writes to send to its disk.
type Syncer interface {
	Sync() error
}

// SyncAt syncs the file system that holds name (fsync, W57-S06), or, when
// that one is no Syncer itself (an overlay, whose layers lie on others), all.
func (v *VFS) SyncAt(name string) error {
	if m, _, ok := v.resolve(name); ok {
		if s, ok := m.fsys.(Syncer); ok {
			return s.Sync()
		}
	}
	return v.Sync()
}

// Quiescer is a Syncer that can also leave its disk as an unmount does
// (W57-S05: a journal emptied). It may be written again after.
type Quiescer interface {
	Quiesce() error
}

// settle is what a file system does that is unmounted, or whose machine
// goes away.
func settle(s Syncer) error {
	if q, ok := s.(Quiescer); ok {
		return q.Quiesce()
	}
	return s.Sync()
}

// Quiesce is Sync before a restart or a power-off.
func (v *VFS) Quiesce() error { return v.syncEach(settle) }

// Sync syncs every mounted Syncer and returns the first error; since
// W39-S02 every Syncer mounted in any view of v's family (views.go), once.
func (v *VFS) Sync() error { return v.syncEach(Syncer.Sync) }

func (v *VFS) syncEach(do func(Syncer) error) error {
	var first error
	for _, s := range v.syncers() {
		if err := do(s); err != nil && first == nil {
			first = err
		}
	}
	return first
}
