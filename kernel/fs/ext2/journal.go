package ext2

// journal.go - a volume that was cut off (W57-S02): Linux left changes in
// its journal (kernel/fs/jbd2) that the rest of the disk lacks. A volume
// this kernel will write has them put in their places and the journal
// marked empty; one it only reads gets them laid over the disk in memory,
// and no byte of the disk changes. Never mounts a volume whose journal is
// damaged or elsewhere: what it held is part of the volume.
// Docs: docs/03-decisions/ADR-0021-ext4.md.

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"burrow/kernel/fs/jbd2"
)

const (
	sJournalInum = 224
	sLastOrphan  = 232
)

// Replay is what a mount found in the journal; all zero after a clean
// unmount.
type Replay struct {
	Transactions int
	Blocks       int
	Orphans      int  // removed or shortened files whose blocks were freed (orphanlist.go)
	OnDisk       bool // else in memory only
}

// String is what the log says about it, "" when there was nothing.
func (r Replay) String() string {
	s := ""
	switch {
	case r.Transactions > 0 && r.OnDisk:
		s = fmt.Sprintf("not unmounted cleanly: %s of its journal replayed", count(r.Transactions, "transaction"))
	case r.Transactions > 0:
		s = fmt.Sprintf("not unmounted cleanly: %s read from its journal, the disk left as it is", count(r.Transactions, "transaction"))
	}
	if r.Orphans > 0 {
		s = strings.TrimPrefix(fmt.Sprintf("%s, %s freed", s, count(r.Orphans, "orphan")), ", ")
	}
	return s
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// journalLog is the journal's inode as jbd2's row of blocks.
type journalLog struct {
	f *FS
	m *blockMap
}

func (l journalLog) block(n uint32) (int64, error) {
	blk, err := l.m.lookup(uint64(n))
	if err == nil && blk == 0 {
		err = fmt.Errorf("the journal has a hole at its block %d", n)
	}
	return int64(blk) * l.f.sb.blockSize, err
}

func (l journalLog) ReadLog(n uint32, b []byte) error {
	off, err := l.block(n)
	if err == nil {
		_, err = l.f.r.ReadAt(b, off)
	}
	return err
}

// openLog reads the journal of the volume behind r, whose superblock is b.
// Only the first group's descriptor is looked at: the others may be among
// what the journal holds.
func openLog(r io.ReaderAt, sb super, b []byte) (journalLog, *jbd2.Journal, error) {
	ino := le.Uint32(b[sJournalInum:])
	if sb.compat&compatHasJournal == 0 || ino == 0 || ino >= sb.firstIno || ino > sb.inodesPerGroup {
		return journalLog{}, nil, refusal("ext2: the volume was not unmounted cleanly, and its journal is not on it")
	}
	first := sb
	first.groups = 1
	_, tables, err := first.readDescs(func(b []byte, off int64) error {
		_, err := r.ReadAt(b, off)
		return err
	})
	if err != nil {
		return journalLog{}, nil, err
	}
	f := &FS{r: r, sb: sb, tables: tables}
	in, err := f.inode(ino)
	if err != nil {
		return journalLog{}, nil, fmt.Errorf("ext2: the journal: %w", err)
	}
	if !in.isReg() || in.size/sb.blockSize > int64(sb.blocks) {
		return journalLog{}, nil, errors.New("ext2: the journal's inode is damaged")
	}
	l := journalLog{f, newBlockMap(f, in)}
	j, err := jbd2.Load(l, int(sb.blockSize), uint32(in.size/sb.blockSize))
	if err != nil {
		return journalLog{}, nil, fmt.Errorf("ext2: %w", err)
	}
	for blk := range j.Blocks {
		if blk >= uint64(sb.blocks) {
			return journalLog{}, nil, fmt.Errorf("ext2: the journal has a block %d, past the volume", blk)
		}
	}
	return l, j, nil
}

// recovered is the volume behind r with its journal's changes: a reader
// that shows them, or, when disk is not nil, r itself with them written.
func recovered(r io.ReaderAt, disk Disk, sb super, b []byte) (io.ReaderAt, Replay, error) {
	l, j, err := openLog(r, sb, b)
	if err != nil {
		return nil, Replay{}, err
	}
	o := &overlay{r: r, blockSize: sb.blockSize, at: make(map[int64]patch, len(j.Blocks))}
	for blk, w := range j.Blocks {
		off, err := l.block(w.Log)
		if err != nil {
			return nil, Replay{}, err
		}
		o.at[int64(blk)] = patch{off, w.Escaped}
	}
	done := Replay{Transactions: j.Transactions, Blocks: len(j.Blocks), OnDisk: disk != nil}
	if disk == nil {
		return o, done, nil
	}
	return r, done, o.writeOut(disk, l, j)
}

// overlay shows the newest version of each block the journal has.
type overlay struct {
	r         io.ReaderAt
	blockSize int64
	at        map[int64]patch // the volume's block -> its newest version
}

type patch struct {
	off     int64 // in the journal, on the same disk
	escaped bool
}

func (o *overlay) ReadAt(p []byte, off int64) (int, error) {
	n, err := o.r.ReadAt(p, off)
	for pos := off; pos < off+int64(n); { // a block, or the part of it p has, at a time
		blk, in := pos/o.blockSize, pos%o.blockSize
		size := min(o.blockSize-in, off+int64(n)-pos)
		if w, ok := o.at[blk]; ok {
			part := p[pos-off : pos-off+size]
			if err := o.newest(part, w, in); err != nil {
				return int(pos - off), err
			}
		}
		pos += size
	}
	return n, err
}

// newest reads p from byte in of w's block on.
func (o *overlay) newest(p []byte, w patch, in int64) error {
	if _, err := o.r.ReadAt(p, w.off+in); err != nil {
		return err
	}
	if w.escaped && in < int64(len(jbd2.Magic)) {
		copy(p, jbd2.Magic[in:])
	}
	return nil
}

// writeOut puts every block in its place, then marks the journal empty,
// then the volume whole, each on the disk before the next: cut off between
// them, the next mount does it all again.
func (o *overlay) writeOut(disk Disk, l journalLog, j *jbd2.Journal) error {
	b := make([]byte, o.blockSize)
	for blk, w := range o.at {
		if err := o.newest(b, w, 0); err != nil {
			return err
		}
		if _, err := disk.WriteAt(b, blk*o.blockSize); err != nil {
			return err
		}
	}
	if err := disk.Flush(); err != nil {
		return err
	}
	off, err := l.block(0)
	if err != nil {
		return err
	}
	if _, err := disk.WriteAt(j.Clean(), off); err != nil {
		return err
	}
	if err := disk.Flush(); err != nil {
		return err
	}
	sb := make([]byte, superSize)
	if _, err := disk.ReadAt(sb, superOffset); err != nil {
		return err
	}
	le.PutUint32(sb[sFeatureIncompat:], le.Uint32(sb[sFeatureIncompat:])&^incompatRecover)
	if le.Uint32(sb[sFeatureROCompat:])&roCompatMetadataCsum != 0 {
		le.PutUint32(sb[sChecksum:], crc32c(^uint32(0), sb[:sChecksum]))
	}
	if _, err := disk.WriteAt(sb, superOffset); err != nil {
		return err
	}
	return disk.Flush()
}
