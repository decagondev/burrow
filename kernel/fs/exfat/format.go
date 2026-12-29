package exfat

// format.go - making an empty exFAT volume, for the tests and for
// cmd/mkexfat, which builds the stick the smoke reads. The kernel never
// formats a disk. The up-case table is Unicode's simple upper case, one
// unit to one, as the specification's recommended table is for the letters
// people use. Checked with fsck.exfat (tests/regression/exfat_interop.sh).

import (
	"fmt"
	"io"
	"unicode"
)

// Options are what Format can be told; zeros mean its own choice.
type Options struct {
	Label        string // 11 UTF-16 units at most
	ClusterBytes int64  // a power of two from 512 up; by default as mkfs.exfat
	Serial       uint32
}

const (
	minVolumeBytes = 1 << 20
	fatAtBytes     = 64 << 10 // room for the two boot regions
	formatShift    = 9        // 512-byte sectors
	formatSector   = 1 << formatShift
)

func defaultCluster(sizeBytes int64) int64 {
	switch {
	case sizeBytes <= 256<<20:
		return 4 << 10
	case sizeBytes <= 32<<30:
		return 32 << 10
	}
	return 128 << 10
}

func roundUp(n, to int64) int64 { return (n + to - 1) / to * to }

// Format writes an empty volume of sizeBytes to w.
func Format(w io.WriterAt, sizeBytes int64, o Options) error {
	cb := o.ClusterBytes
	if cb == 0 {
		cb = defaultCluster(sizeBytes)
	}
	label := utf16Of(o.Label)
	if sizeBytes < minVolumeBytes || cb < formatSector || cb > 32<<20 || cb&(cb-1) != 0 || len(label) > 11 {
		return fmt.Errorf("exfat: cannot format %d bytes in clusters of %d with label %q", sizeBytes, cb, o.Label)
	}
	fatBytes := roundUp(((sizeBytes-fatAtBytes)/cb+firstCluster)*4, formatSector)
	heap := roundUp(fatAtBytes+fatBytes, cb)
	clusters := (sizeBytes - heap) / cb
	table, bitmapBytes := encodeUpcase(), (clusters+7)/8
	f := &FS{clusterBytes: cb, heapStart: heap, fatStart: fatAtBytes, clusters: uint32(max(clusters, 0)), disk: formatDisk{w}}
	// the bitmap, the up-case table and the root, each one run, chained
	var runs [3][]run
	used := uint32(0)
	for i, n := range []int64{bitmapBytes, int64(len(table)), cb} {
		runs[i] = []run{{0, firstCluster + used, f.clustersFor(n)}}
		used += runs[i][0].n
	}
	if int64(used) > clusters {
		return fmt.Errorf("exfat: %d bytes hold no more than the tables", sizeBytes)
	}
	bitmap := make([]byte, bitmapBytes)
	for i := uint32(0); i < used; i++ {
		bitmap[i/8] |= 1 << (i % 8)
	}
	root := rootEntries(label, runs[0][0].first, bitmapBytes, runs[1][0].first, table)
	if err := f.put(make([]byte, heap), 0); err != nil { // boot regions and the FAT
		return err
	}
	for i, data := range [][]byte{bitmap, table, root} {
		whole := make([]byte, int64(runs[i][0].n)*cb)
		copy(whole, data)
		if err := f.writeRuns(runs[i], whole, 0); err != nil {
			return err
		}
		if err := f.link(runs[i], 0); err != nil {
			return err
		}
	}
	if err := f.put(le.AppendUint32(le.AppendUint32(nil, 0xFFFFFFF8), fatEnd), fatAtBytes); err != nil {
		return err
	}
	boot := bootRegion(sizeBytes, heap, fatBytes, uint32(clusters), runs[2][0].first, cb, o.Serial)
	if err := f.put(boot, int64(len(boot))); err != nil { // the backup first: no half-made volume mounts
		return err
	}
	return f.put(boot, 0)
}

// rootEntries are the root directory's: the label, the bitmap, the table.
func rootEntries(label []uint16, bitmapAt uint32, bitmapBytes int64, tableAt uint32, table []byte) []byte {
	b := make([]byte, 3*entryBytes)
	b[0], b[1] = typeLabel, byte(len(label))
	for i, c := range label {
		le.PutUint16(b[2+2*i:], c)
	}
	bm, up := b[entryBytes:], b[2*entryBytes:]
	bm[0], up[0] = typeBitmap, typeUpcase
	le.PutUint32(bm[seFirst:], bitmapAt)
	le.PutUint64(bm[seLength:], uint64(bitmapBytes))
	le.PutUint32(up[ueChecksum:], sum32(0, table))
	le.PutUint32(up[seFirst:], tableAt)
	le.PutUint64(up[seLength:], uint64(len(table)))
	return b
}

// bootRegion is the twelve sectors a volume starts with, twice.
func bootRegion(sizeBytes, heap, fatBytes int64, clusters, root uint32, cb int64, serial uint32) []byte {
	b := make([]byte, 12*formatSector)
	copy(b, "\xEB\x76\x90"+fsName)
	le.PutUint64(b[bsVolumeLength:], uint64(sizeBytes>>formatShift))
	le.PutUint32(b[bsFatOffset:], fatAtBytes>>formatShift)
	le.PutUint32(b[bsFatLength:], uint32(fatBytes>>formatShift))
	le.PutUint32(b[bsHeapOffset:], uint32(heap>>formatShift))
	le.PutUint32(b[bsClusterCount:], clusters)
	le.PutUint32(b[bsRootCluster:], root)
	le.PutUint32(b[bsSerial:], serial)
	le.PutUint16(b[bsRevision:], 0x0100)
	b[bsSectorShift] = formatShift
	for int64(formatSector)<<b[bsClusterShift] < cb {
		b[bsClusterShift]++
	}
	b[bsNumberOfFats], b[bsDriveSelect] = 1, 0x80
	for i := bsBootCode; i < bsSignature; i++ {
		b[i] = 0xF4 // hlt: this volume does not boot
	}
	le.PutUint16(b[bsSignature:], 0xAA55)
	for s := 1; s <= 8; s++ { // the extended boot sectors' signatures
		le.PutUint32(b[(s+1)*formatSector-4:], 0xAA550000)
	}
	sum := bootChecksum(b[:11*formatSector])
	for i := 11 * formatSector; i < len(b); i += 4 {
		le.PutUint32(b[i:], sum)
	}
	return b
}

// encodeUpcase is the up-case table as stored: runs of units that are their
// own upper case as 0xFFFF and a count.
func encodeUpcase() []byte {
	upper := func(c int) uint16 {
		if u := unicode.ToUpper(rune(c)); u < 1<<16 && (c < 0xD800 || c > 0xDFFF) {
			return uint16(u)
		}
		return uint16(c)
	}
	var out []byte
	for c := 0; c < 1<<16; {
		n := 0
		for c+n < 1<<16 && n < 0xFFFF && upper(c+n) == uint16(c+n) {
			n++
		}
		if n > 2 || n > 0 && c+n == 1<<16 {
			out = le.AppendUint16(le.AppendUint16(out, 0xFFFF), uint16(n))
			c += n
			continue
		}
		out = le.AppendUint16(out, upper(c))
		c++
	}
	return out
}

// formatDisk is a writer as the Disk that FS writes to.
type formatDisk struct{ io.WriterAt }

func (formatDisk) ReadAt([]byte, int64) (int, error) { return 0, io.EOF }
func (formatDisk) Flush() error                      { return nil }
