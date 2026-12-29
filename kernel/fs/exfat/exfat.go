package exfat

// exfat.go - mounting a volume: the boot sector's numbers, checked, then
// the allocation bitmap, the up-case table and the label from the root
// directory. The bitmap stays in memory (a bit per cluster); directories
// are read when they are first walked (dir.go). The boot region's checksum
// must match: a volume whose main boot sector is damaged is not guessed at.

import (
	"errors"
	"fmt"
	"io"
	"math/bits"
	"sync"
	"unicode/utf16"

	"burrow/kernel/pagecache"
)

// Disk is what a writable mount needs: byte access both ways and a flush.
type Disk interface {
	io.ReaderAt
	io.WriterAt
	Flush() error
}

// FS is a mounted volume. Safe for concurrent use: f.mu guards everything
// below it; file data is read without it, through runs taken under it.
type FS struct {
	r            io.ReaderAt
	disk         Disk // nil: read-only
	Label        string
	sectorBytes  int64
	clusterBytes int64
	fatStart     int64 // byte offset of the FAT in use
	heapStart    int64 // byte offset of cluster 2
	clusters     uint32
	up           *upcase
	unclean      bool // it was not unmounted cleanly: its dirty flag stays

	mu       sync.Mutex
	root     *node
	loaded   int // nodes in memory (dir.go, evict)
	nextID   uint64
	bitmap   []byte
	bmRuns   []run
	bmDirty  map[int64]bool // the bitmap's sectors, by index, changed in memory
	free     uint32
	nextFree uint32 // the cluster index (0 = cluster 2) where a search starts
	flags    uint16 // VolumeFlags as on the disk
	pending  bool   // something was written since the last Sync
	broken   error  // a write failed half way: no more writes
	cache    *pagecache.Cache
	vol      uint64
}

// UseCache makes files read through c. Call it once, before the volume is
// shared.
func (f *FS) UseCache(c *pagecache.Cache) { f.cache, f.vol = c, c.NewVolume() }

// Unclean says whether the volume was in use when it was last unplugged.
func (f *FS) Unclean() bool { return f.unclean }

// Probe says whether r's boot sector is an exFAT volume's.
func Probe(r io.ReaderAt) bool {
	b := make([]byte, bootSectorBytes)
	_, err := r.ReadAt(b, 0)
	return err == nil && isBoot(b)
}

func isBoot(b []byte) bool {
	return string(b[bsFileSystemName:bsFileSystemName+8]) == fsName && le.Uint16(b[bsSignature:]) == 0xAA55
}

// MountRW mounts the volume on d for reading and writing; one with two
// FATs, which only TexFAT makes, stays read-only.
func MountRW(d Disk) (*FS, error) {
	f, twoFats, err := mount(d)
	if err == nil && !twoFats {
		f.disk = d
	}
	return f, err
}

// Mount mounts the volume behind r for reading.
func Mount(r io.ReaderAt) (*FS, error) {
	f, _, err := mount(r)
	return f, err
}

func mount(r io.ReaderAt) (f *FS, twoFats bool, err error) {
	b := make([]byte, bootSectorBytes)
	if _, err := r.ReadAt(b, 0); err != nil {
		return nil, false, fmt.Errorf("exfat: boot sector: %w", err)
	}
	if !isBoot(b) {
		return nil, false, errors.New("exfat: not an exFAT volume")
	}
	ss, cs := b[bsSectorShift], b[bsClusterShift]
	fats := b[bsNumberOfFats]
	if ss < 9 || ss > 12 || cs > 25-ss || fats < 1 || fats > 2 || b[bsRevision+1] != 1 {
		return nil, false, errors.New("exfat: implausible boot sector")
	}
	f = &FS{r: r, sectorBytes: 1 << ss, clusterBytes: 1 << (ss + cs), clusters: le.Uint32(b[bsClusterCount:]),
		flags: le.Uint16(b[bsVolumeFlags:]), bmDirty: map[int64]bool{}}
	length, fatLen := le.Uint64(b[bsVolumeLength:]), int64(le.Uint32(b[bsFatLength:]))
	fatOff, heapOff := int64(le.Uint32(b[bsFatOffset:])), int64(le.Uint32(b[bsHeapOffset:]))
	switch {
	case length > 1<<62>>ss || f.clusters == 0 || f.clusters > fatBad-firstCluster,
		fatOff < 24 || fatLen<<ss < (int64(f.clusters)+firstCluster)*4,
		heapOff < fatOff+fatLen*int64(fats),
		uint64(heapOff)+uint64(f.clusters)<<cs > length:
		return nil, false, errors.New("exfat: the boot sector's areas overlap or pass the volume's end")
	}
	if err := f.checkBootRegion(); err != nil {
		return nil, false, err
	}
	if f.flags&flagActiveFat != 0 && fats == 2 {
		fatOff += fatLen
	}
	f.fatStart, f.heapStart = fatOff<<ss, heapOff<<ss
	f.unclean = f.flags&flagDirty != 0
	f.root = &node{fs: f, name: ".", attr: attrDirectory, first: le.Uint32(b[bsRootCluster:])}
	if f.root.runs, err = f.chain(f.root.first, 0); err != nil {
		return nil, false, fmt.Errorf("exfat: root directory: %w", err)
	}
	f.root.size = int64(countOf(f.root.runs)) * f.clusterBytes
	f.root.valid = f.root.size
	return f, fats == 2, f.readRoot(int(f.flags & flagActiveFat))
}

// checkBootRegion compares sector 11 with the checksum of the eleven
// before it (the volume flags and the percentage in use left out).
func (f *FS) checkBootRegion() error {
	b := make([]byte, 12*f.sectorBytes)
	if _, err := f.r.ReadAt(b, 0); err != nil {
		return fmt.Errorf("exfat: boot region: %w", err)
	}
	if want := le.Uint32(b[11*f.sectorBytes:]); bootChecksum(b[:11*f.sectorBytes]) != want {
		return errors.New("exfat: the boot region's checksum is wrong")
	}
	return nil
}

func bootChecksum(b []byte) uint32 {
	c := sum32(0, b[:bsVolumeFlags])
	c = sum32(c, b[bsVolumeFlags+2:bsPercentInUse])
	return sum32(c, b[bsPercentInUse+1:])
}

// readRoot finds the bitmap (the one for the FAT in use), the up-case table
// and the label among the root's entries, and reads them.
func (f *FS) readRoot(activeFat int) error {
	raw, err := f.readDirData(f.root)
	if err != nil {
		return err
	}
	for ; len(raw) >= entryBytes && raw[0] != typeEnd; raw = raw[entryBytes:] {
		first, n := le.Uint32(raw[seFirst:]), int64(le.Uint64(raw[seLength:]))
		switch raw[0] {
		case typeBitmap:
			if int(raw[1]&1) == activeFat && f.bitmap == nil {
				err = f.readBitmap(first, n)
			}
		case typeUpcase:
			if f.up == nil {
				err = f.readUpcase(first, n, le.Uint32(raw[ueChecksum:]))
			}
		case typeLabel:
			units := make([]uint16, min(raw[1], 11))
			for i := range units {
				units[i] = le.Uint16(raw[2+2*i:])
			}
			f.Label = string(utf16.Decode(units))
		}
		if err != nil {
			return err
		}
	}
	if f.bitmap == nil || f.up == nil {
		return errors.New("exfat: no allocation bitmap or no up-case table")
	}
	return nil
}

func (f *FS) readBitmap(first uint32, n int64) (err error) {
	need := (int64(f.clusters) + 7) / 8
	if n < need || n > need+f.clusterBytes {
		return errors.New("exfat: the allocation bitmap has the wrong size")
	}
	if f.bmRuns, err = f.chain(first, f.clustersFor(need)); err != nil {
		return err
	}
	if f.bitmap, err = f.readWhole(f.bmRuns, need); err != nil {
		return err
	}
	used := 0
	for _, b := range f.bitmap {
		used += bits.OnesCount8(b)
	}
	f.free = f.clusters - min(uint32(used), f.clusters)
	return nil
}

func (f *FS) readUpcase(first uint32, n int64, want uint32) error {
	if n <= 0 || n > 2*(1<<16) {
		return errors.New("exfat: the up-case table has the wrong size")
	}
	runs, err := f.chain(first, f.clustersFor(n))
	if err != nil {
		return err
	}
	raw, err := f.readWhole(runs, n)
	if err != nil {
		return err
	}
	if sum32(0, raw) != want {
		return errors.New("exfat: the up-case table's checksum is wrong")
	}
	f.up = decodeUpcase(raw)
	return nil
}
