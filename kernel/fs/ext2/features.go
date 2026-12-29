package ext2

// features.go - what a volume's feature words allow (W57-S01, ADR-0021):
// each feature ext2, ext3 and ext4 know is refused, read only, or kept
// true when writing. A journal to be replayed is journal.go's, before any
// of this counts. An incompatible one this file does not name is
// refused, a read-only-compatible one keeps the volume read-only (as
// Linux does), and every refusal names its feature. Never mounts a volume
// whose journal still holds changes the rest of the disk lacks. Docs:
// docs/03-decisions/ADR-0021-ext4.md; e2fsprogs' lib/ext2fs/ext2_fs.h.

import (
	"fmt"
	"strings"
	"syscall"
)

const (
	compatHasJournal   = 0x0004
	compatExtAttr      = 0x0008 // extended attributes in use (W41-S02, xattrfmt.go)
	compatOrphanFile   = 0x1000
	compatSparseSuper2 = 0x0200 // superblock copies in two named groups only

	incompatFiletype   = 0x0002 // directory entries carry the file's type
	incompatRecover    = 0x0004 // the journal must be replayed first
	incompatJournalDev = 0x0008 // the volume is another one's journal
	incompatMetaBG     = 0x0010 // descriptors spread over the volume
	incompatExtents    = 0x0040
	incompat64Bit      = 0x0080
	incompatMMP        = 0x0100
	incompatFlexBG     = 0x0200 // a group's tables may lie in another group
	incompatEAInode    = 0x0400
	incompatDirData    = 0x1000
	incompatCsumSeed   = 0x2000 // the checksums' seed is kept, not made from the UUID
	incompatLargeDir   = 0x4000
	incompatInlineData = 0x8000
	incompatEncrypt    = 0x10000
	incompatCasefold   = 0x20000

	roCompatSparseSuper  = 0x0001 // superblock copies in some groups only
	roCompatLargeFile    = 0x0002 // i_size_high holds a file's upper 32 bits
	roCompatHugeFile     = 0x0008 // i_blocks has 48 bits
	roCompatGDTCsum      = 0x0010 // crc16 in each descriptor
	roCompatDirNlink     = 0x0020
	roCompatExtraIsize   = 0x0040
	roCompatBigalloc     = 0x0200
	roCompatMetadataCsum = 0x0400  // crc32c on all metadata
	roCompatOrphans      = 0x10000 // the orphan file has some (orphanlist.go)

	readIncompat = incompatFiletype | incompatRecover | incompatMetaBG | incompatExtents | incompat64Bit |
		incompatFlexBG | incompatCsumSeed | incompatLargeDir
	writtenIncompat = incompatFiletype | incompatExtents | incompatMetaBG | incompat64Bit | incompatFlexBG | incompatCsumSeed
	writtenROCompat = roCompatSparseSuper | roCompatLargeFile | roCompatHugeFile | roCompatGDTCsum |
		roCompatDirNlink | roCompatExtraIsize | roCompatMetadataCsum | roCompatOrphans
	ext4Incompat = readIncompat &^ (incompatFiletype | incompatRecover)
	ext4ROCompat = roCompatHugeFile | roCompatGDTCsum | roCompatDirNlink | roCompatExtraIsize |
		roCompatMetadataCsum | roCompatOrphans
)

// refusals are the incompatible features with a reason of their own.
var refusals = []struct {
	bit  uint32
	what string
}{
	{incompatJournalDev, "holds only another volume's journal"},
	{incompatMMP, "is protected against being mounted twice (mmp), which Burrow does not do"},
	{incompatEAInode, "keeps large attributes in inodes of their own (ea_inode)"},
	{incompatDirData, "keeps data in its directory entries (dirdata)"},
	{incompatInlineData, "keeps small files inside their inodes (inline_data)"},
	{incompatEncrypt, "has encrypted files (encrypt)"},
	{incompatCasefold, "has directories that ignore case (casefold)"},
}

// refused says why a volume with these features cannot be mounted, or nil.
func refused(incompat, roCompat uint32) error {
	if incompat&^readIncompat == 0 && roCompat&roCompatBigalloc == 0 {
		return nil
	}
	var why []string
	for _, r := range refusals {
		if incompat&r.bit != 0 {
			why = append(why, r.what)
			incompat &^= r.bit
		}
	}
	if roCompat&roCompatBigalloc != 0 {
		why = append(why, "counts its space in clusters (bigalloc)")
	}
	if rest := incompat &^ readIncompat; rest != 0 {
		why = append(why, fmt.Sprintf("has incompatible features %#x this kernel does not know", rest))
	}
	return refusal("ext2: the volume " + strings.Join(why, ", and "))
}

// refusal is why a volume is not mounted; mount(2) answers EINVAL.
type refusal string

func (r refusal) Error() string { return string(r) }
func (r refusal) Unwrap() error { return syscall.EINVAL }

// writable says whether every feature can be kept true by a writer.
func (s *super) writable() bool {
	return s.incompat&^(writtenIncompat|incompatRecover) == 0 && s.roCompat&^writtenROCompat == 0
}

// kind is what Linux's tools call a volume with these features.
func (s *super) kind() string {
	switch {
	case s.incompat&ext4Incompat != 0 || s.roCompat&ext4ROCompat != 0:
		return "ext4"
	case s.compat&compatHasJournal != 0:
		return "ext3"
	}
	return "ext2"
}

// Kind is "ext2", "ext3" or "ext4", by the volume's features.
func (f *FS) Kind() string { return f.sb.kind() }
