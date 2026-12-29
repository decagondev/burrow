// Package jbd2 reads the journal of an ext3 or ext4 volume (W57-S02): the
// log Linux's jbd2 keeps of metadata blocks before they go to their own
// places. After a crash, the transactions with a commit block hold the
// newest version of their blocks; the volume is whole only with them.
// Load finds those blocks, and Clean marks the journal empty once they are
// in place. The journal is seen as its own row of blocks, numbered from 0;
// where they lie is the caller's business. Never writes a block of the
// volume, and never takes a transaction without its commit block, or one
// whose sums are wrong, for a whole one.
// Docs: docs/03-decisions/ADR-0021-ext4.md; Linux's include/linux/jbd2.h,
// fs/jbd2/recovery.c.
package jbd2

// format.go - the on-disk format, big-endian throughout, and its checksums.

import (
	"encoding/binary"
	"hash/crc32"
)

var be = binary.BigEndian

const (
	magic = 0xC03B3998

	// every block of the log but the data starts with a header
	hType      = 4
	hSequence  = 8
	headerSize = 12

	typeDescriptor = 1
	typeCommit     = 2
	typeSuperV1    = 3
	typeSuperV2    = 4
	typeRevoke     = 5

	// the superblock, the journal's block 0
	sBlockSize    = 12
	sMaxLen       = 16
	sFirst        = 20
	sSequence     = 24
	sStart        = 28 // 0: the journal is empty
	sErrno        = 32
	sIncompat     = 40
	sUUID         = 48
	uuidLen       = 16
	sChecksumType = 80
	sNumFC        = 84
	sChecksum     = 252
	superSize     = 1024
	csumCRC32C    = 4

	incompatRevoke     = 0x01
	incompat64Bit      = 0x02
	incompatAsync      = 0x04 // the commit block may be there without its data
	incompatCsumV2     = 0x08
	incompatCsumV3     = 0x10
	incompatFastCommit = 0x20
	knownIncompat      = incompatRevoke | incompat64Bit | incompatAsync | incompatCsumV2 | incompatCsumV3 | incompatFastCommit

	// a descriptor's tags, one for each data block that follows it
	tagEscaped  = 1 // the data began with the magic number, zeroed in the log
	tagSameUUID = 2 // no UUID follows the tag
	tagLast     = 8

	revokeCount   = 12 // bytes in use, the header's 16 among them
	revokeRecords = 16
	commitSum     = 16
	tailSize      = 4 // a descriptor's or revoke block's sum, at its end
)

// Magic is what an escaped block starts with in its own place.
var Magic = [4]byte{magic >> 24, magic >> 16 & 0xFF, magic >> 8 & 0xFF, magic & 0xFF}

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// crc32c continues crc over p without inversion at either end.
func crc32c(crc uint32, p []byte) uint32 { return ^crc32.Update(^crc, castagnoli, p) }

// sumWithout is the sum of b with the four bytes at off counted as zeros.
func sumWithout(seed uint32, b []byte, off int) uint32 {
	return crc32c(crc32c(crc32c(seed, b[:off]), make([]byte, 4)), b[off+4:])
}

// tag is where one data block of a transaction belongs.
type tag struct {
	blk     uint64
	flags   uint32
	sum     uint32
	hasSum  bool
	sumMask uint32
}

// tags decodes a descriptor block; ok is false when they run off its end.
func (j *Journal) tags(b []byte) (out []tag, ok bool) {
	end, size := len(b), 8
	switch {
	case j.incompat&incompatCsumV3 != 0:
		size = 16
	default:
		if j.incompat&incompatCsumV2 != 0 {
			size += 2
		}
		if j.incompat&incompat64Bit != 0 {
			size += 4
		}
	}
	if j.hasSums() {
		end -= tailSize
	}
	for off := headerSize; off+size <= end; {
		t := tag{blk: uint64(be.Uint32(b[off:]))}
		if j.incompat&incompatCsumV3 != 0 {
			t.flags, t.sum, t.hasSum, t.sumMask = be.Uint32(b[off+4:]), be.Uint32(b[off+12:]), true, ^uint32(0)
			if j.incompat&incompat64Bit != 0 {
				t.blk |= uint64(be.Uint32(b[off+8:])) << 32
			}
		} else {
			t.flags = uint32(be.Uint16(b[off+6:]))
			if j.incompat&incompatCsumV2 != 0 {
				t.sum, t.hasSum, t.sumMask = uint32(be.Uint16(b[off+4:])), true, 0xFFFF
			}
			if j.incompat&incompat64Bit != 0 {
				t.blk |= uint64(be.Uint32(b[off+8:])) << 32
			}
		}
		out = append(out, t)
		if t.flags&tagLast != 0 {
			return out, true
		}
		if off += size; t.flags&tagSameUUID == 0 {
			off += uuidLen
		}
	}
	return out, true // a full block needs no last tag
}

// revoked decodes a revoke block: blocks whose older versions in the log
// must not be written back.
func (j *Journal) revoked(b []byte) ([]uint64, bool) {
	n, size, end := int(be.Uint32(b[revokeCount:])), 4, len(b)
	if j.incompat&incompat64Bit != 0 {
		size = 8
	}
	if j.hasSums() {
		end -= tailSize
	}
	if n < revokeRecords || n > end {
		return nil, false
	}
	var out []uint64
	for off := revokeRecords; off+size <= n; off += size {
		if size == 8 {
			out = append(out, be.Uint64(b[off:]))
		} else {
			out = append(out, uint64(be.Uint32(b[off:])))
		}
	}
	return out, true
}

func (j *Journal) hasSums() bool { return j.incompat&(incompatCsumV2|incompatCsumV3) != 0 }

// tailOK checks a descriptor's or revoke block's sum, where there is one.
func (j *Journal) tailOK(b []byte) bool {
	at := len(b) - tailSize
	return !j.hasSums() || sumWithout(j.seed, b, at) == be.Uint32(b[at:])
}

func (j *Journal) commitOK(b []byte) bool {
	return !j.hasSums() || sumWithout(j.seed, b, commitSum) == be.Uint32(b[commitSum:])
}

// dataOK checks a data block as the log holds it.
func (j *Journal) dataOK(t tag, seq uint32, b []byte) bool {
	return !t.hasSum || crc32c(crc32c(j.seed, be.AppendUint32(nil, seq)), b)&t.sumMask == t.sum
}
