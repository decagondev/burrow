package jbd2

// write.go - transactions as Linux's jbd2 writes them (W57-S05): descriptor
// blocks, each followed by the blocks it names, revoke blocks, and the
// commit block that makes them count. A Writer only lays them out and says
// where in the log each goes; the caller writes them, and must have all of
// a transaction but its commit block on the disk before that one. Never
// lets a transaction reach the oldest one still needed: Fits says when the
// tail must move first. Docs: docs/03-decisions/ADR-0021-ext4.md.

import (
	"errors"
	"time"
)

const (
	commitSec  = 48
	commitNsec = 56
)

// Block is one block of the volume, as it shall be after the transaction.
type Block struct {
	Num  uint64
	Data []byte
}

// Write is a block of the log and where it goes.
type Write struct {
	At   uint32
	Data []byte
}

// Writer appends transactions to an empty journal.
type Writer struct {
	j    *Journal
	head uint32 // where the next block goes
	used uint32 // from the tail to the head
	last int64  // the last commit's second
}

// NewWriter goes on with the journal j, whose log must be empty by now.
// sums and wide (64-bit block numbers) are what the volume has.
func NewWriter(j *Journal, sums, wide bool) (*Writer, error) {
	if be.Uint32(j.super[hType:]) != typeSuperV2 {
		return nil, errors.New("jbd2: a journal of the first version, which has no revoke records")
	}
	if j.incompat&(incompatFastCommit|incompatAsync) != 0 {
		return nil, errors.New("jbd2: a journal with fast or asynchronous commits")
	}
	j.incompat |= incompatRevoke
	if wide {
		j.incompat |= incompat64Bit
	}
	if sums && !j.hasSums() {
		j.incompat |= incompatCsumV3
	}
	be.PutUint32(j.super[sIncompat:], j.incompat)
	if j.hasSums() {
		j.super[sChecksumType] = csumCRC32C
		j.seed = crc32c(^uint32(0), j.super[sUUID:sUUID+uuidLen])
	}
	j.next++ // the unfinished transaction at an old log's end may have that number
	return &Writer{j: j, head: j.first}, nil
}

// Super is the journal's block 0 with the tail at the head: what the log
// held until now is forgotten. With empty nothing follows either.
func (w *Writer) Super(empty bool) []byte {
	w.used = 0
	start := w.head
	if empty {
		start = 0
	}
	return w.j.superblock(start, w.j.next)
}

func (j *Journal) superblock(start, seq uint32) []byte {
	b := append([]byte(nil), j.super...)
	be.PutUint32(b[sStart:], start)
	be.PutUint32(b[sSequence:], seq)
	if j.hasSums() {
		be.PutUint32(b[sChecksum:], sumWithout(^uint32(0), b[:superSize], sChecksum))
	}
	return b
}

func (j *Journal) tagSize() int {
	if j.incompat&incompatCsumV3 != 0 {
		return 16
	}
	size := 8
	if j.incompat&incompatCsumV2 != 0 {
		size += 2
	}
	if j.incompat&incompat64Bit != 0 {
		size += 4
	}
	return size
}

// tagsPerBlock is how many blocks one descriptor names.
func (j *Journal) tagsPerBlock() int {
	return (j.blockSize - headerSize - tailSize - uuidLen) / j.tagSize()
}

func (j *Journal) revokeSize() int {
	if j.incompat&incompat64Bit != 0 {
		return 8
	}
	return 4
}

func (j *Journal) revokesPerBlock() int {
	return (j.blockSize - revokeRecords - tailSize) / j.revokeSize()
}

// size is the log blocks of a transaction.
func (w *Writer) size(blocks, revokes int) int {
	t, r := w.j.tagsPerBlock(), w.j.revokesPerBlock()
	return (blocks+t-1)/t + blocks + (revokes+r-1)/r + 1
}

// Fits says whether a transaction can follow those in the log.
func (w *Writer) Fits(blocks, revokes int) bool {
	return int(w.used)+w.size(blocks, revokes) < int(w.j.last-w.j.first)
}

// Room is how many log blocks there are.
func (w *Writer) Room() int { return int(w.j.last - w.j.first) }

func (w *Writer) next(b []byte) Write {
	at := w.head
	w.head = w.j.after(w.head, 1)
	w.used++
	return Write{at, b}
}

func (w *Writer) header(kind uint32) []byte {
	b := make([]byte, w.j.blockSize)
	be.PutUint32(b, magic)
	be.PutUint32(b[hType:], kind)
	be.PutUint32(b[hSequence:], w.j.next)
	return b
}

func (w *Writer) seal(b []byte) {
	if w.j.hasSums() {
		at := len(b) - tailSize
		be.PutUint32(b[at:], sumWithout(w.j.seed, b, at))
	}
}

// Transaction lays out one that Fits: body first, commit once body is on
// the disk. revokes are blocks whose copies in the log up to now must not be
// written back; none may be in blocks.
func (w *Writer) Transaction(blocks []Block, revokes []uint64, now time.Time) (body []Write, commit Write) {
	j := w.j
	for r := revokes; len(r) > 0; {
		n := min(len(r), j.revokesPerBlock())
		b := w.header(typeRevoke)
		at := revokeRecords
		for _, blk := range r[:n] {
			if j.revokeSize() == 8 {
				be.PutUint64(b[at:], blk)
			} else {
				be.PutUint32(b[at:], uint32(blk))
			}
			at += j.revokeSize()
		}
		be.PutUint32(b[revokeCount:], uint32(at))
		w.seal(b)
		body, r = append(body, w.next(b)), r[n:]
	}
	for len(blocks) > 0 {
		n := min(len(blocks), j.tagsPerBlock())
		desc := w.header(typeDescriptor)
		body = append(body, w.next(desc))
		at := headerSize
		for i, blk := range blocks[:n] {
			data, flags := blk.Data, uint32(0)
			if be.Uint32(data) == magic {
				data, flags = append([]byte(nil), data...), tagEscaped
				clear(data[:4])
			}
			if i > 0 {
				flags |= tagSameUUID
			}
			if i == n-1 {
				flags |= tagLast
			}
			w.putTag(desc[at:], blk.Num, flags, crc32c(crc32c(j.seed, be.AppendUint32(nil, j.next)), data))
			if at += j.tagSize(); i == 0 {
				at += copy(desc[at:], j.super[sUUID:sUUID+uuidLen])
			}
			body = append(body, w.next(data))
		}
		w.seal(desc)
		blocks = blocks[n:]
	}
	c := w.header(typeCommit)
	w.last = max(w.last, now.Unix()) // recovery takes a commit older than the one before for a stale one
	be.PutUint64(c[commitSec:], uint64(w.last))
	be.PutUint32(c[commitNsec:], uint32(now.Nanosecond()))
	if j.hasSums() {
		be.PutUint32(c[commitSum:], sumWithout(j.seed, c, commitSum))
	}
	j.next++
	return body, w.next(c)
}

// putTag is the reverse of tags, for one.
func (w *Writer) putTag(b []byte, blk uint64, flags, sum uint32) {
	be.PutUint32(b, uint32(blk))
	wide := w.j.incompat&incompat64Bit != 0
	if w.j.incompat&incompatCsumV3 != 0 {
		be.PutUint32(b[4:], flags)
		be.PutUint32(b[8:], uint32(blk>>32))
		be.PutUint32(b[12:], sum)
		return
	}
	be.PutUint16(b[6:], uint16(flags))
	if w.j.incompat&incompatCsumV2 != 0 {
		be.PutUint16(b[4:], uint16(sum))
	}
	if wide {
		be.PutUint32(b[8:], uint32(blk>>32))
	}
}
