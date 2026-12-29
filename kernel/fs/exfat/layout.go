// Package exfat reads and writes exFAT volumes (W56-S03), what cameras and
// sticks past 32 GiB come formatted with: the allocation bitmap, the
// up-case table, directory entry sets with their checksums, and files whose
// clusters lie in one run or are chained by the FAT. It is an io/fs.FS over
// an io.ReaderAt, checked with fstest.TestFS and against exfatprogs both
// ways (tests/regression/exfat_interop.sh). Every change reaches the disk
// data first, then the FAT and the bitmap, then the entry set, so a cut in
// the power loses space at worst (powercut_test.go). It never trusts a
// number on the volume it has not checked, and never writes a volume with
// two FATs (TexFAT).
//
// Reference: Microsoft's "exFAT file system specification"; the offsets
// below are named after its fields. Docs: WAVE-56-everyday-pieces.md (S03).
package exfat

import (
	"encoding/binary"
	"time"
)

var le = binary.LittleEndian

const (
	// main boot sector
	bsFileSystemName = 3 // "EXFAT   "
	bsVolumeLength   = 72
	bsFatOffset      = 80
	bsFatLength      = 84
	bsHeapOffset     = 88
	bsClusterCount   = 92
	bsRootCluster    = 96
	bsSerial         = 100
	bsRevision       = 104
	bsVolumeFlags    = 106
	bsSectorShift    = 108
	bsClusterShift   = 109
	bsNumberOfFats   = 110
	bsDriveSelect    = 111
	bsPercentInUse   = 112
	bsBootCode       = 120
	bsSignature      = 510

	bootSectorBytes = 512
	fsName          = "EXFAT   "
	flagActiveFat   = 1 << 0
	flagDirty       = 1 << 1

	fatEnd       = 0xFFFFFFFF
	fatBad       = 0xFFFFFFF7
	firstCluster = 2

	entryBytes  = 32
	maxDirBytes = 256 << 20 // the specification's cap on a directory
	maxNameLen  = 255       // UTF-16 units
	nameChars   = 15        // UTF-16 units in each file name entry

	// entry types
	typeEnd     = 0x00
	typeInUse   = 0x80
	typeUnused  = 0x05 // a deleted file entry: free, and not the end
	typeBitmap  = 0x81
	typeUpcase  = 0x82
	typeLabel   = 0x83
	typeFile    = 0x85
	typeStream  = 0xC0
	typeName    = 0xC1
	secondaries = 0xC0 // both bits set: a secondary entry in use

	// file entry
	feCount      = 1
	feChecksum   = 2
	feAttr       = 4
	feCreated    = 8
	feModified   = 12
	feAccessed   = 16
	feCreated10  = 20
	feModified10 = 21
	feCreatedTZ  = 22
	feModifiedTZ = 23
	feAccessedTZ = 24

	// stream extension entry (its first cluster and length sit where the
	// bitmap's and the up-case table's entries keep theirs)
	seFlags    = 1
	seNameLen  = 3
	seNameHash = 4
	seValid    = 8
	seFirst    = 20
	seLength   = 24

	ueChecksum = 4 // the up-case table entry's TableChecksum

	flagAlloc      = 1 << 0 // AllocationPossible
	flagNoFatChain = 1 << 1 // the clusters are one run; the FAT says nothing

	attrReadOnly  = 0x01
	attrDirectory = 0x10
	attrArchive   = 0x20

	tzUTC = 0x80 // OffsetValid, zero quarters of an hour
)

// setChecksum is an entry set's checksum: every byte but the field's own.
func setChecksum(set []byte) uint16 {
	var c uint16
	for i, b := range set {
		if i == feChecksum || i == feChecksum+1 {
			continue
		}
		c = (c<<15 | c>>1) + uint16(b)
	}
	return c
}

// sum32 is the boot region's and the up-case table's checksum, continued
// from c.
func sum32(c uint32, data []byte) uint32 {
	for _, b := range data {
		c = (c<<31 | c>>1) + uint32(b)
	}
	return c
}

// unpackTime reads a timestamp, its 10 ms steps and its zone (quarters of
// an hour; without one the time is taken as UTC).
func unpackTime(ts uint32, tens, zone byte) time.Time {
	t := time.Date(int(ts>>25)+1980, time.Month(ts>>21&0xF), int(ts>>16&0x1F),
		int(ts>>11&0x1F), int(ts>>5&0x3F), int(ts&0x1F)*2, 0, time.UTC)
	t = t.Add(time.Duration(min(tens, 199)) * 10 * time.Millisecond)
	if zone&tzUTC != 0 {
		quarters := int(int8(zone<<1)) / 2 // seven bits, signed
		t = t.Add(-time.Duration(quarters) * 15 * time.Minute)
	}
	return t
}

// packTime is t in UTC, clamped to the years the format has.
func packTime(t time.Time) (ts uint32, tens byte) {
	t = t.UTC()
	switch {
	case t.Year() < 1980:
		t = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	case t.Year() > 2107:
		t = time.Date(2107, 12, 31, 23, 59, 58, 0, time.UTC)
	}
	ts = uint32(t.Year()-1980)<<25 | uint32(t.Month())<<21 | uint32(t.Day())<<16 |
		uint32(t.Hour())<<11 | uint32(t.Minute())<<5 | uint32(t.Second()/2)
	return ts, byte(t.Second()%2*100 + t.Nanosecond()/int(10*time.Millisecond))
}
