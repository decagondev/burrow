// Package ntfs reads NTFS volumes, Windows' own disks (W56-S04). It is an
// io/fs.FS over an io.ReaderAt and has nothing to write with: no function
// here takes a writer. It reads the master file table with its fixups,
// attributes inside a record and outside it, attribute lists, run lists,
// sparse files and LZNT1-compressed ones, and directories' B+ trees. What
// it cannot read it refuses, and says why (Warn): files encrypted by
// Windows (EFS), files Windows keeps in its other compressed form (WOF) or
// in the cloud, and BitLocker volumes.
//
// A number on the volume is checked before it is used: damage gives an
// error, never a panic or an endless loop (damage_test.go).
//
// Reference: the Linux-NTFS project's documentation and [MS-FSCC], [MS-XCA]
// (LZNT1). Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S04).
package ntfs

import (
	"encoding/binary"
	"time"
)

var le = binary.LittleEndian

const (
	// boot sector
	bsOEM            = 3 // "NTFS    "
	bsSectorBytes    = 0x0B
	bsClusterSectors = 0x0D
	bsTotalSectors   = 0x28
	bsMFTCluster     = 0x30
	bsRecordClusters = 0x40
	bootBytes        = 512

	oemNTFS      = "NTFS    "
	oemBitLocker = "-FVE-FS-"

	// the volume's own files, by their record number
	recMFT       = 0
	recVolume    = 3
	recRoot      = 5
	recBitmap    = 6
	recUpcase    = 10
	firstUserRec = 24 // the ones below are the volume's own, and hidden

	fixupStride = 512 // the last two bytes of each hold a check, whatever the sector

	// file record
	frUSAOffset  = 0x04
	frUSACount   = 0x06
	frSequence   = 0x10
	frAttrs      = 0x14
	frFlags      = 0x16
	frUsed       = 0x18
	frBase       = 0x20
	frHeader     = 0x30
	recInUse     = 1 << 0
	recDirectory = 1 << 1
	refMask      = 1<<48 - 1 // a reference is a record number and 16 bits of sequence

	// attribute header
	atLength     = 0x04
	atNonRes     = 0x08
	atNameLen    = 0x09
	atNameOffset = 0x0A
	atFlags      = 0x0C
	atValueLen   = 0x10 // resident
	atValueOff   = 0x14
	atStartVCN   = 0x10 // non-resident
	atLastVCN    = 0x18
	atRunsOffset = 0x20
	atUnitShift  = 0x22
	atSize       = 0x30
	atInitSize   = 0x38
	atResHeader  = 0x18
	atNonHeader  = 0x40

	attrCompressed = 0x00FF
	attrEncrypted  = 0x4000

	// attribute types
	typeStandardInfo = 0x10
	typeAttrList     = 0x20
	typeFileName     = 0x30
	typeVolumeName   = 0x60
	typeVolumeInfo   = 0x70
	typeData         = 0x80
	typeIndexRoot    = 0x90
	typeIndexAlloc   = 0xA0
	typeReparse      = 0xC0
	typeEnd          = 0xFFFFFFFF

	volumeDirty = 1 << 0 // VOLUME_INFORMATION's flags, at 0x0A

	// an attribute list's entry
	alLength = 0x04
	alRef    = 0x10
	alMin    = 0x1A

	// index: a header, then entries
	irBlockBytes  = 0x08 // index root
	irHeader      = 0x10
	ibVCN         = 0x10 // index block ("INDX")
	ibHeader      = 0x18
	ihEntries     = 0x00
	ihUsed        = 0x04
	ieLength      = 0x08
	ieKeyLength   = 0x0A
	ieFlags       = 0x0C
	ieKey         = 0x10
	entrySubnode  = 1 << 0
	entryLast     = 1 << 1
	indexName     = "$I30"
	minIndexEntry = 0x10

	// FILE_NAME, a directory entry's key
	fnFlags     = 0x38
	fnReparse   = 0x3C
	fnNameLen   = 0x40
	fnNamespace = 0x41
	fnName      = 0x42
	spaceDOS    = 2 // the 8.3 name beside a long one

	// file attributes
	faReadOnly  = 0x1
	faReparse   = 0x400
	faOffline   = 0x1000
	faRecall    = 0x400000   // the data is in the cloud
	faDirectory = 0x10000000 // in FILE_NAME only

	// reparse points
	tagSymlink   = 0xA000000C
	tagJunction  = 0xA0000003
	tagLXSymlink = 0xA000001D // WSL's
	tagWOF       = 0x80000017 // "compact /exe" and CompactOS
	tagDedup     = 0x80000013
	maxEABytes   = 0xFFFF // less than any tag

	maxClusterBytes = 2 << 20
	maxRecordBytes  = 64 << 10
	maxListBytes    = 256 << 10 // an attribute list's cap, NTFS's own
	upcaseBytes     = 2 << 16
)

// epoch is 1601-01-01, where NTFS starts counting in steps of 100 ns.
var epoch = time.Date(1601, 1, 1, 0, 0, 0, 0, time.UTC)

func unpackTime(v uint64) time.Time {
	const perSecond = 10_000_000
	if v > 1<<62 { // no year a file has
		return epoch
	}
	return time.Unix(epoch.Unix()+int64(v/perSecond), int64(v%perSecond)*100).UTC()
}
