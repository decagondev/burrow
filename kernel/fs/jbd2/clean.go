package jbd2

// clean.go - the journal's superblock once everything the log held is in
// its own place.

// Clean is the journal's block 0 for an empty log. Its next transaction
// gets a number no block of the old log can have, the unfinished one's at
// its end included. Write it only when the blocks of Blocks are on the disk
// and flushed.
func (j *Journal) Clean() []byte {
	return j.superblock(0, j.next+1)
}
