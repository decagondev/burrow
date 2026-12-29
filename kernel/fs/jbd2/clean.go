package jbd2

// clean.go - the journal's superblock once everything the log held is in
// its own place.

// Clean is the journal's block 0 for an empty log. Its next transaction
// gets a number no block of the old log can have, the unfinished one's at
// its end included. Write it only when the blocks of Blocks are on the disk
// and flushed.
func (j *Journal) Clean() []byte {
	b := append([]byte(nil), j.super...)
	be.PutUint32(b[sStart:], 0)
	be.PutUint32(b[sSequence:], j.next+1)
	if j.hasSums() {
		be.PutUint32(b[sChecksum:], sumWithout(^uint32(0), b[:superSize], sChecksum))
	}
	return b
}
