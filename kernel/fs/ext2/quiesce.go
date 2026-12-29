package ext2

// quiesce.go - a journal taken into use and laid to rest (W57-S05): the
// superblock says "replay me" from before the first commit until an
// unmount, a restart or a power-off, when everything is in its place and
// the journal empty. Never clears the flag before that is on the disk.
// Docs: docs/03-decisions/ADR-0021-ext4.md.

// activate makes the volume say that its journal is in use, before the
// first commit block since it was at rest.
func (j *journal) activate(f *FS) error {
	if j.active {
		return nil
	}
	if err := j.emptyLog(false); err != nil {
		return err
	}
	if err := j.setRecover(f, true); err != nil {
		return err
	}
	j.active = true
	return j.disk.Flush()
}

// setRecover changes the flag on the disk's superblock, the last committed
// one, and in the one to be committed next.
func (j *journal) setRecover(f *FS, on bool) error {
	b := make([]byte, superSize)
	if _, err := j.disk.ReadAt(b, superOffset); err != nil {
		return err
	}
	for _, sb := range [][]byte{b, f.super} {
		flags := le.Uint32(sb[sFeatureIncompat:]) &^ incompatRecover
		if on {
			flags |= incompatRecover
		}
		le.PutUint32(sb[sFeatureIncompat:], flags)
	}
	sealSuper(b)
	if _, err := j.disk.WriteAt(b, superOffset); err != nil {
		return err
	}
	if block := j.running[uint32(superOffset/j.bs)]; block != nil { // it waits there too
		at := superOffset % j.bs
		copy(block[at+sFeatureIncompat:], f.super[sFeatureIncompat:sFeatureIncompat+4])
		sealSuper(block[at : at+superSize])
	}
	return nil
}

// Quiesce is Sync, and leaves a volume with a journal as an unmount does:
// everything in its place, the journal empty, the volume whole without
// it. The next change takes the journal into use again.
func (f *FS) Quiesce() error {
	if err := f.Sync(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.log == nil || !f.log.active || f.pending || !f.Writable() {
		return nil
	}
	if err := f.log.emptyLog(true); err != nil {
		return f.stop(err)
	}
	if err := f.log.setRecover(f, false); err != nil {
		return f.stop(err)
	}
	f.log.active = false
	return f.stop(f.disk.Flush())
}
