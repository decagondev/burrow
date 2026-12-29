package jbd2

// load.go - what a crash left in the log: from the first transaction still
// needed, each one that has its commit block, up to the first that has not.
// The last committed version of each block counts, unless a later (or the
// same) transaction revoked it. A transaction is only cut short by the end
// of the log: when its own blocks are damaged and yet its commit block is
// there, the disk lost something it had, and that is an error.

import (
	"errors"
	"fmt"
)

// Log reads the journal's block n into b.
type Log interface {
	ReadLog(n uint32, b []byte) error
}

// Where is a block's newest version: the log's block, whose first four
// bytes are the magic number when Escaped (the log holds zeros there).
type Where struct {
	Log     uint32
	Escaped bool
}

// Journal is a journal as it was found.
type Journal struct {
	Blocks       map[uint64]Where // the volume's block -> its newest version
	Transactions int              // how many whole ones the log holds
	log          Log
	super        []byte
	blockSize    int
	first, last  uint32 // the log proper: [first, last)
	next         uint32 // the sequence number after the last whole transaction
	incompat     uint32
	seed         uint32
}

var errDamaged = errors.New("jbd2: the journal is damaged")

// Load reads the journal of blocks blocks of blockSize bytes behind log.
func Load(log Log, blockSize int, blocks uint32) (*Journal, error) {
	j := &Journal{Blocks: map[uint64]Where{}, log: log, blockSize: blockSize, super: make([]byte, blockSize)}
	if err := log.ReadLog(0, j.super); err != nil {
		return nil, err
	}
	s := j.super
	if be.Uint32(s) != magic || be.Uint32(s[hType:]) != typeSuperV1 && be.Uint32(s[hType:]) != typeSuperV2 {
		return nil, fmt.Errorf("%w: no superblock", errDamaged)
	}
	if be.Uint32(s[hType:]) == typeSuperV2 {
		j.incompat = be.Uint32(s[sIncompat:])
	}
	if rest := j.incompat &^ knownIncompat; rest != 0 {
		return nil, fmt.Errorf("jbd2: the journal has features %#x this kernel does not know", rest)
	}
	if j.hasSums() {
		if s[sChecksumType] != csumCRC32C || sumWithout(^uint32(0), s[:superSize], sChecksum) != be.Uint32(s[sChecksum:]) {
			return nil, fmt.Errorf("%w: its superblock has a wrong checksum", errDamaged)
		}
		j.seed = crc32c(^uint32(0), s[sUUID:sUUID+uuidLen])
	}
	j.first, j.last, j.next = be.Uint32(s[sFirst:]), be.Uint32(s[sMaxLen:]), be.Uint32(s[sSequence:])
	if be.Uint32(s[sBlockSize:]) != uint32(blockSize) || j.last > blocks || j.first == 0 || j.first >= j.last {
		return nil, fmt.Errorf("%w: implausible geometry", errDamaged)
	}
	start := be.Uint32(s[sStart:])
	if start == 0 {
		return j, nil
	}
	if j.incompat&incompatFastCommit != 0 { // its last blocks are a log of another format
		return nil, errors.New("jbd2: the journal has fast commits, which Burrow cannot replay")
	}
	if j.incompat&incompatAsync != 0 && !j.hasSums() {
		return nil, errors.New("jbd2: the journal has asynchronous commits without checksums, which Burrow cannot replay")
	}
	if start < j.first || start >= j.last {
		return nil, fmt.Errorf("%w: it starts at block %d of %d", errDamaged, start, j.last)
	}
	return j, j.scan(start)
}

// after is the log's block n blocks after at: it goes round.
func (j *Journal) after(at, n uint32) uint32 {
	return j.first + uint32((uint64(at-j.first)+uint64(n))%uint64(j.last-j.first))
}

// written is one data block of a transaction.
type written struct {
	tag
	at uint32
}

// scan goes through the log's transactions from start on.
func (j *Journal) scan(start uint32) error {
	type transaction struct {
		seq    uint32
		blocks []written
	}
	var whole []transaction
	revoked := map[uint64]uint32{}
	b := make([]byte, j.blockSize)
	at, left := start, j.last-j.first
scanning:
	for left > 0 {
		cur, revokes := transaction{seq: j.next}, []uint64(nil)
		committed, broken := false, false
		for left > 0 && !committed {
			if err := j.log.ReadLog(at, b); err != nil {
				return err
			}
			if be.Uint32(b) != magic || be.Uint32(b[hSequence:]) != cur.seq {
				if !broken {
					break // the end of the log
				}
				at, left = j.after(at, 1), left-1
				continue // past what is broken, only its commit block is looked for
			}
			step := uint32(1)
			switch be.Uint32(b[hType:]) {
			case typeDescriptor:
				tags, ok := j.tags(b)
				if !ok || !j.tailOK(b) || uint32(len(tags)) >= left {
					broken = true
					break
				}
				for i, t := range tags {
					cur.blocks = append(cur.blocks, written{t, j.after(at, uint32(i)+1)})
				}
				step += uint32(len(tags))
			case typeRevoke:
				blks, ok := j.revoked(b)
				if !ok || !j.tailOK(b) {
					broken = true
				}
				revokes = append(revokes, blks...)
			case typeCommit:
				if !j.commitOK(b) {
					break scanning // written in part: the last one, never finished
				}
				committed = true
			default:
				broken = true
			}
			at, left = j.after(at, step), left-step
		}
		if !committed {
			break
		}
		if broken {
			return fmt.Errorf("%w: transaction %d was committed, and part of it is lost", errDamaged, cur.seq)
		}
		for _, blk := range revokes {
			revoked[blk] = cur.seq
		}
		whole = append(whole, cur)
		j.next++
	}
	for _, t := range whole {
		for _, w := range t.blocks {
			if err := j.log.ReadLog(w.at, b); err != nil {
				return err
			}
			if !j.dataOK(w.tag, t.seq, b) {
				return fmt.Errorf("%w: transaction %d's copy of block %d has a wrong checksum", errDamaged, t.seq, w.blk)
			}
			if by, ok := revoked[w.blk]; ok && int32(by-t.seq) >= 0 {
				continue
			}
			j.Blocks[w.blk] = Where{w.at, w.flags&tagEscaped != 0}
		}
	}
	j.Transactions = len(whole)
	return nil
}
