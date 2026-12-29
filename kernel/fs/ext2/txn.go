package ext2

// txn.go - a volume's own journal (W57-S05): between two syncs every
// changed metadata block waits in memory, over the disk for whoever reads;
// Sync writes them to the journal as one transaction, so that after a cut
// all of it counts or none. The order: files' data and the log's blocks, a
// flush, the commit block, a flush. Then the blocks go to their places in
// the cache, which may write them whenever it likes; the next flush has them
// there, and only then is their room in the log taken again.
// Two rules keep a replay from doing harm: a freed block is not given out
// before its freeing is committed (nothing old may point at new data), and
// one the log has a copy of gets a revoke record (no old metadata may land
// on what lives there next). Never sends metadata to its place before its
// commit. Docs: docs/03-decisions/ADR-0021-ext4.md.

import (
	"errors"
	"io"
	"slices"
	"sync"
	"syscall"

	"burrow/kernel/fs/jbd2"
)

// maxTxnBlocks bounds what waits in memory (16 MiB of 4 KiB blocks); a
// small journal bounds it to a quarter of itself.
const maxTxnBlocks = 4096

// journal is the volume's running transaction and its log. Its fields but
// running change only under FS.mu's write lock.
type journal struct {
	disk   Disk
	bs     int64
	log    journalLog
	w      *jbd2.Writer
	max    int             // blocks a transaction may grow to
	active bool            // the log is in use: the volume says it must be replayed
	revoke map[uint32]bool // freed in this transaction, and in the log
	freed  map[uint32]bool // freed in this transaction
	logged map[uint32]bool // blocks with a copy in the log

	mu      sync.RWMutex // block files read without FS.mu
	running map[uint32][]byte
}

// startJournal gives a writable volume that has a journal the use of it.
// A volume whose journal cannot be written stays read-only (NoJournal).
func (f *FS) startJournal() {
	if f.sb.compat&compatHasJournal == 0 || !f.Writable() {
		return
	}
	var w *jbd2.Writer
	l, j, err := openLog(f.disk, f.sb, f.super)
	if err == nil {
		w, err = jbd2.NewWriter(j, f.sb.hasCsum(), f.sb.incompat&incompat64Bit != 0)
	}
	if err != nil {
		f.NoJournal, f.ReadOnlyFeatures = err, true
		return
	}
	f.log = &journal{disk: f.disk, bs: f.sb.blockSize, log: l, w: w, max: min(maxTxnBlocks, w.Room()/4),
		revoke: map[uint32]bool{}, freed: map[uint32]bool{}, logged: map[uint32]bool{}, running: map[uint32][]byte{}}
	f.r = f.log
}

// ReadAt shows the disk with the running transaction's blocks over it.
func (j *journal) ReadAt(p []byte, off int64) (int, error) {
	j.mu.RLock()
	defer j.mu.RUnlock() // to the end: a commit moves blocks from here to the disk
	n, err := j.disk.ReadAt(p, off)
	if len(j.running) == 0 {
		return n, err
	}
	for blk := off / j.bs; blk*j.bs < off+int64(n); blk++ {
		if b := j.running[uint32(blk)]; b != nil {
			overlap(p[:n], off, b, blk*j.bs)
		}
	}
	return n, err
}

// overlap copies the part of src, which starts at srcOff, that dst covers.
func overlap(dst []byte, dstOff int64, src []byte, srcOff int64) {
	if srcOff < dstOff {
		copy(dst, src[min(dstOff-srcOff, int64(len(src))):])
	} else {
		copy(dst[srcOff-dstOff:], src)
	}
}

// putMeta writes metadata b at byte off: into the running transaction, or
// on a volume without a journal to the disk.
func (f *FS) putMeta(b []byte, off int64) error {
	if f.log == nil {
		_, err := f.disk.WriteAt(b, off)
		return err
	}
	j := f.log
	for blk := off / j.bs; blk*j.bs < off+int64(len(b)); blk++ {
		whole := make([]byte, j.bs)
		if off > blk*j.bs || off+int64(len(b)) < (blk+1)*j.bs { // a part: the rest as it is
			if _, err := j.ReadAt(whole, blk*j.bs); err != nil && err != io.EOF {
				return err
			}
		}
		overlap(whole, blk*j.bs, b, off)
		j.mu.Lock()
		j.running[uint32(blk)] = whole
		j.mu.Unlock()
	}
	return nil
}

// free notes that blk was freed: its waiting change goes, its copy in the
// log is revoked, and nobody gets it before the commit.
func (j *journal) free(blk uint32) {
	j.mu.Lock()
	delete(j.running, blk)
	j.mu.Unlock()
	if j.logged[blk] {
		j.revoke[blk] = true
	}
	j.freed[blk] = true
}

// held says whether blk is free but not yet to be given out.
func (f *FS) held(blk uint32) bool { return f.log != nil && f.log.freed[blk] }

// commit makes the running transaction count. One too big for the log goes
// in parts: a cut between them needs e2fsck, as every cut did without a
// journal; only removing files of hundreds of gigabytes comes near.
func (f *FS) commitLog() error {
	j := f.log
	blocks := make([]jbd2.Block, 0, len(j.running))
	for blk, b := range j.running {
		blocks = append(blocks, jbd2.Block{Num: uint64(blk), Data: b})
	}
	slices.SortFunc(blocks, func(a, b jbd2.Block) int { return int(int64(a.Num) - int64(b.Num)) })
	revokes := make([]uint64, 0, len(j.revoke))
	for blk := range j.revoke {
		revokes = append(revokes, uint64(blk))
	}
	if err := j.activate(f); err != nil {
		return err
	}
	for part := max(1, j.w.Room()/2); len(blocks) > 0; revokes = nil {
		n := min(len(blocks), part)
		if err := j.commit(f, blocks[:n], revokes); err != nil {
			return err
		}
		blocks = blocks[n:]
	}
	clear(j.revoke)
	clear(j.freed)
	return nil
}

func (j *journal) commit(f *FS, blocks []jbd2.Block, revokes []uint64) error {
	if !j.w.Fits(len(blocks), len(revokes)) {
		if err := j.emptyLog(false); err != nil {
			return err
		}
		revokes = nil // what they were for is gone
	}
	body, commit := j.w.Transaction(blocks, revokes, f.now())
	for _, b := range body {
		if err := j.writeLog(b); err != nil {
			return err
		}
	}
	if err := j.disk.Flush(); err != nil { // the files' data with it
		return err
	}
	if err := j.writeLog(commit); err != nil {
		return err
	}
	if err := j.disk.Flush(); err != nil {
		return err
	}
	for _, r := range revokes {
		delete(j.logged, uint32(r))
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, b := range blocks { // committed: now they may go home
		if _, err := j.disk.WriteAt(b.Data, int64(b.Num)*j.bs); err != nil {
			return err
		}
		j.logged[uint32(b.Num)] = true
		delete(j.running, uint32(b.Num))
	}
	return nil
}

func (j *journal) writeLog(w jbd2.Write) error {
	off, err := j.log.block(w.At)
	if err == nil {
		_, err = j.disk.WriteAt(w.Data, off)
	}
	return err
}

// emptyLog gets every committed block home, then forgets the log; when
// done, nothing is to follow.
func (j *journal) emptyLog(done bool) error {
	if err := j.disk.Flush(); err != nil {
		return err
	}
	if err := j.writeLog(jbd2.Write{At: 0, Data: j.w.Super(done)}); err != nil {
		return err
	}
	clear(j.logged)
	return j.disk.Flush()
}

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

// stop ends all writing to a volume whose journal could not be written:
// what it has on the disk is whole, and more changes could not be. A nil err
// is no reason.
func (f *FS) stop(err error) error {
	if err != nil && f.log != nil {
		f.stopped.Store(true)
	}
	return err
}

// noRoom says whether err came from blocks that a commit would free.
func (f *FS) noRoom(err error) bool {
	return errors.Is(err, syscall.ENOSPC) && f.log != nil && len(f.log.freed) > 0
}
