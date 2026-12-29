package ext2

// csum.go - the checksums of ext4's metadata, checked as it is read
// (W57-S01) and made as it is written (S03, the seal functions): crc32c over a seed made from the volume's UUID (metadata_csum),
// or the older crc16 of the group descriptors alone (gdt_csum). What each
// sum covers is written beside its function. A sum that does not match is
// an error, never repaired or ignored. Pure functions over byte slices.
// Docs: docs/04-plan/waves/WAVE-57-ext4.md; Linux's
// Documentation/filesystems/ext4 (checksums).

import (
	"errors"
	"fmt"
	"hash/crc32"
)

const (
	sUUID         = 104
	uuidLen       = 16
	sChecksumType = 0x175 // 1: crc32c, the only one
	sChecksumSeed = 0x270
	sChecksum     = 0x3FC
	csumCRC32C    = 1

	bgChecksum       = 30
	iGeneration      = 100
	iChecksumLo      = 124
	iChecksumHi      = 130
	xhChecksum       = 16
	dirTailSize      = 12 // an entry of inode 0 and type 0xDE holding the block's sum
	dirTailType      = 0xDE
	dirTailCsum      = 8
	extentTailLength = 4
)

var errChecksum = errors.New("a wrong checksum")

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// crc32c continues crc over p as Linux's ext4_chksum does: no inversion at
// either end.
func crc32c(crc uint32, p []byte) uint32 { return ^crc32.Update(^crc, castagnoli, p) }

func crc32cLE(crc, v uint32) uint32 { return crc32c(crc, le.AppendUint32(nil, v)) }

// crc16 continues crc over p (the polynomial 0x8005, reflected), as Linux's
// lib/crc16.
func crc16(crc uint16, p []byte) uint16 {
	for _, b := range p {
		crc ^= uint16(b)
		for range 8 {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

func (s *super) hasCsum() bool { return s.roCompat&roCompatMetadataCsum != 0 }

// checkSuper checks superblock b's own sum and sets s's seed.
func (s *super) checkSuper(b []byte) error {
	copy(s.uuid[:], b[sUUID:])
	if !s.hasCsum() {
		return nil
	}
	if b[sChecksumType] != csumCRC32C {
		return fmt.Errorf("ext2: checksums of type %d", b[sChecksumType])
	}
	if crc32c(^uint32(0), b[:sChecksum]) != le.Uint32(b[sChecksum:]) {
		return fmt.Errorf("ext2: the superblock has %w", errChecksum)
	}
	s.seed = crc32c(^uint32(0), s.uuid[:])
	if s.incompat&incompatCsumSeed != 0 {
		s.seed = le.Uint32(b[sChecksumSeed:])
	}
	return nil
}

// descCsum is the sum of group g's descriptor d: the group's number and
// the descriptor without its sum.
func (s *super) descCsum(g uint32, d []byte) uint16 {
	num := le.AppendUint32(nil, g)
	if s.hasCsum() { // the sum's own place counts as zeros
		c := crc32c(crc32c(s.seed, num), d[:bgChecksum])
		c = crc32c(c, []byte{0, 0})
		return uint16(crc32c(c, d[bgChecksum+2:]))
	}
	c := crc16(crc16(crc16(0xFFFF, s.uuid[:]), num), d[:bgChecksum]) // skips it
	return crc16(c, d[bgChecksum+2:])
}

func (s *super) checkDesc(g uint32, d []byte) error {
	if s.roCompat&(roCompatMetadataCsum|roCompatGDTCsum) != 0 && s.descCsum(g, d) != le.Uint16(d[bgChecksum:]) {
		return fmt.Errorf("ext2: group %d's descriptor has %w", g, errChecksum)
	}
	return nil
}

// sealSuper gives superblock b its sum, where the volume has them.
func sealSuper(b []byte) {
	if le.Uint32(b[sFeatureROCompat:])&roCompatMetadataCsum != 0 {
		le.PutUint32(b[sChecksum:], crc32c(^uint32(0), b[:sChecksum]))
	}
}

// inodeSeed starts every sum that belongs to inode ino of generation gen.
func (s *super) inodeSeed(ino, gen uint32) uint32 {
	return crc32cLE(crc32cLE(s.seed, ino), gen)
}

// inodeSum is inode b's sum and whether all 32 bits of it are kept: where
// the inode has room for the upper half, else 16.
func inodeSum(seed uint32, b []byte) (sum uint32, whole bool) {
	zero := []byte{0, 0}
	c := crc32c(crc32c(seed, b[:iChecksumLo]), zero)
	c = crc32c(c, b[iChecksumLo+2:oldInodeSize])
	if len(b) > oldInodeSize {
		rest := b[oldInodeSize:]
		if le.Uint16(b[iExtraIsize:]) >= iChecksumHi+2-oldInodeSize {
			whole = true
			c = crc32c(crc32c(c, b[oldInodeSize:iChecksumHi]), zero)
			rest = b[iChecksumHi+2:]
		}
		c = crc32c(c, rest)
	}
	return c, whole
}

func (s *super) checkInode(seed uint32, b []byte) error {
	if !s.hasCsum() {
		return nil
	}
	sum, whole := inodeSum(seed, b)
	if uint16(sum) != le.Uint16(b[iChecksumLo:]) || whole && uint16(sum>>16) != le.Uint16(b[iChecksumHi:]) {
		return errChecksum
	}
	return nil
}

func (s *super) sealInode(ino uint32, b []byte) {
	if !s.hasCsum() {
		return
	}
	sum, whole := inodeSum(s.inodeSeed(ino, le.Uint32(b[iGeneration:])), b)
	le.PutUint16(b[iChecksumLo:], uint16(sum))
	if whole {
		le.PutUint16(b[iChecksumHi:], uint16(sum>>16))
	}
}

// hasDirTail says whether directory block b ends in an entry for its sum.
func hasDirTail(b []byte) bool {
	t := len(b) - dirTailSize
	return t >= 0 && le.Uint32(b[t:]) == 0 && le.Uint16(b[t+deRecLen:]) == dirTailSize &&
		b[t+deNameLen] == 0 && b[t+deFileType] == dirTailType
}

func dirSumRight(in *inode, b []byte) bool {
	t := len(b) - dirTailSize
	return crc32c(in.seed, b[:t]) == le.Uint32(b[t+dirTailCsum:])
}

// dirTailOf is hasDirTail for block i of directory in. The root of an
// index often ends in what was the block's tail before it became the root,
// with the index's own sum in it (BUG-0293): there only a right sum counts.
func dirTailOf(in *inode, i int64, b []byte) bool {
	return hasDirTail(b) && (i > 0 || in.flags&indexFlag == 0 || dirSumRight(in, b))
}

// checkDirBlock checks a directory's block i, b, by its tail. A block of its
// index has none and is not checked: a linear reader takes no name from it.
func (s *super) checkDirBlock(in *inode, i int64, b []byte) error {
	if s.hasCsum() && dirTailOf(in, i, b) && !dirSumRight(in, b) {
		return fmt.Errorf("inode %d: a directory block with %w", in.ino, errChecksum)
	}
	return nil
}

// checkXattrBlock checks attribute block b, which lives at blk.
func (s *super) checkXattrBlock(blk uint32, b []byte) error {
	if !s.hasCsum() {
		return nil
	}
	if s.xattrSum(blk, b) != le.Uint32(b[xhChecksum:]) {
		return fmt.Errorf("the attribute block %d has %w", blk, errChecksum)
	}
	return nil
}

func (s *super) xattrSum(blk uint32, b []byte) uint32 {
	c := crc32c(crc32c(s.seed, le.AppendUint64(nil, uint64(blk))), b[:xhChecksum])
	return crc32c(crc32c(c, []byte{0, 0, 0, 0}), b[xhChecksum+4:])
}

func (s *super) sealXattrBlock(blk uint32, b []byte) {
	if s.hasCsum() {
		le.PutUint32(b[xhChecksum:], s.xattrSum(blk, b))
	}
}
