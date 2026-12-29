package ntfs

// ntfs.go - mounting a volume, and finding files on it: the boot sector's
// numbers, checked, the master file table (whose first record says where
// the rest of it is), the volume's name and state, and the up-case table;
// then paths walked from the root directory, following links that stay on
// the volume. What Windows had not yet written when it stopped stays in its
// journal, which is not read: Unclean says when there may be some.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/bits"
	"path"
	"strings"
	"sync"
	"syscall"

	"burrow/kernel/fsattr"
	"burrow/kernel/pagecache"
)

// FS is a mounted volume, for reading only. Safe for concurrent use.
type FS struct {
	// Warn is told why a file is refused, once for each reason; it may be
	// nil. Set it before the volume is shared.
	Warn  func(msg string)
	Label string

	r            io.ReaderAt
	clusterBytes int64
	clusters     uint64
	recordBytes  int64
	mft          *stream
	upcase       []uint16
	unclean      bool
	cache        *pagecache.Cache
	vol          uint64

	mu     sync.Mutex
	dirs   map[uint64]*dirState
	cached int // names in dirs
	warned map[string]bool
	space  *fsattr.Space
}

// ErrBitLocker is what a volume locked with BitLocker gives.
var ErrBitLocker = errors.New("ntfs: the volume is encrypted with BitLocker; Burrow cannot unlock it")

// Probe says whether r's boot sector is an NTFS volume's, or one that
// BitLocker has encrypted (which Mount refuses, saying so).
func Probe(r io.ReaderAt) bool {
	b := make([]byte, bootBytes)
	if readAt(r, b, 0) != nil {
		return false
	}
	oem := string(b[bsOEM : bsOEM+8])
	return oem == oemNTFS || oem == oemBitLocker
}

// Mount reads what every later read needs.
func Mount(r io.ReaderAt) (*FS, error) {
	b := make([]byte, bootBytes)
	if err := readAt(r, b, 0); err != nil {
		return nil, fmt.Errorf("ntfs: boot sector: %w", err)
	}
	switch string(b[bsOEM : bsOEM+8]) {
	case oemNTFS:
	case oemBitLocker:
		return nil, ErrBitLocker
	default:
		return nil, errors.New("ntfs: not an NTFS volume")
	}
	f := &FS{r: r, dirs: map[uint64]*dirState{}, warned: map[string]bool{}}
	mftAt, err := f.geometry(b)
	if err != nil {
		return nil, err
	}
	if err := f.openMFT(mftAt); err != nil {
		return nil, fmt.Errorf("master file table: %w", err)
	}
	if err := f.readVolume(); err != nil {
		return nil, fmt.Errorf("volume record: %w", err)
	}
	if err := f.readUpcase(); err != nil {
		return nil, fmt.Errorf("up-case table: %w", err)
	}
	return f, nil
}

// geometry checks the boot sector and says where the file table starts.
func (f *FS) geometry(b []byte) (mftAt int64, err error) {
	sector, per := int64(le.Uint16(b[bsSectorBytes:])), int64(b[bsClusterSectors])
	if per > 0x80 { // a power of two, for clusters past 64 KiB
		per = 1 << min(0x100-per, 32)
	}
	f.clusterBytes = sector * per
	if sector < 512 || sector > 4096 || sector&(sector-1) != 0 || per == 0 || per&(per-1) != 0 || f.clusterBytes > maxClusterBytes {
		return 0, fmt.Errorf("ntfs: sectors of %d bytes, %d to a cluster", sector, per)
	}
	f.clusters = le.Uint64(b[bsTotalSectors:]) / uint64(per)
	if n := int64(int8(b[bsRecordClusters])); n > 0 {
		f.recordBytes = n * f.clusterBytes
	} else {
		f.recordBytes = 1 << min(-n, 32)
	}
	if f.recordBytes < fixupStride || f.recordBytes > maxRecordBytes || f.recordBytes&(f.recordBytes-1) != 0 {
		return 0, fmt.Errorf("ntfs: file records of %d bytes", f.recordBytes)
	}
	lcn := le.Uint64(b[bsMFTCluster:])
	if f.clusters == 0 || f.clusters > 1<<62/uint64(f.clusterBytes) || lcn >= f.clusters {
		return 0, fmt.Errorf("ntfs: the file table at cluster %d of %d", lcn, f.clusters)
	}
	return int64(lcn) * f.clusterBytes, nil
}

// openMFT reads the table's own record, first with the part of the table
// that record itself names, which is where an attribute list for the rest
// must lie.
func (f *FS) openMFT(at int64) error {
	b := make([]byte, f.recordBytes)
	if err := readAt(f.r, b, at); err != nil {
		return err
	}
	r, err := parseRecord(b, recMFT)
	if err != nil {
		return err
	}
	for _, a := range r.attrs {
		if a.kind == typeData && a.name == "" && a.nonRes && a.startVCN == 0 {
			a.size = min(a.size, int64(min(a.lastVCN, f.clusters))*f.clusterBytes+f.clusterBytes)
			if f.mft, err = f.stream([]attr{a}, typeData, ""); err != nil {
				return err
			}
		}
	}
	if f.mft == nil {
		return damaged("no data")
	}
	attrs, err := f.attrs(r)
	if err != nil {
		return err
	}
	f.mft, err = f.stream(attrs, typeData, "")
	return err
}

func (f *FS) readVolume() error {
	r, err := f.record(recVolume)
	if err != nil {
		return err
	}
	if a := find(r.attrs, typeVolumeName); a != nil {
		f.Label = decodeName(a.value)
	}
	if a := find(r.attrs, typeVolumeInfo); a != nil && len(a.value) >= 0x0C {
		f.unclean = le.Uint16(a.value[0x0A:])&volumeDirty != 0
	}
	return nil
}

func (f *FS) readUpcase() error {
	s, err := f.data(recUpcase)
	if err != nil {
		return err
	}
	b := make([]byte, upcaseBytes)
	if err := s.readFull(b, 0); err != nil {
		return err
	}
	f.upcase = make([]uint16, len(b)/2)
	for i := range f.upcase {
		f.upcase[i] = le.Uint16(b[2*i:])
	}
	return nil
}

// data is a file's contents, by its record.
func (f *FS) data(ref uint64) (*stream, error) {
	r, err := f.record(ref)
	if err != nil {
		return nil, err
	}
	attrs, err := f.attrs(r)
	if err != nil {
		return nil, err
	}
	s, err := f.stream(attrs, typeData, "")
	if err == nil && s == nil {
		err = damaged("record %d has no data", r.no)
	}
	return s, err
}

// Unclean says whether Windows marked the volume as needing a check.
func (f *FS) Unclean() bool { return f.unclean }

// UseCache makes files read through c. Call it once, before the volume is
// shared.
func (f *FS) UseCache(c *pagecache.Cache) { f.cache, f.vol = c, c.NewVolume() }

// ReadOnly is true: there is nothing here that writes.
func (f *FS) ReadOnly() bool { return true }

// Space counts the volume's bitmap of used clusters, once.
func (f *FS) Space() fsattr.Space {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.space != nil {
		return *f.space
	}
	total, used := f.clusters, uint64(0)
	// a bitmap has no holes: a damaged one's would be counted for ever
	if s, err := f.data(recBitmap); err == nil && s.size/512 <= int64(s.stored512()) {
		b := make([]byte, 1<<20)
		for at := int64(0); at < int64(total+7)/8; at += int64(len(b)) {
			n, err := s.ReadAt(b[:min(int64(len(b)), int64(total+7)/8-at)], at)
			for _, v := range b[:n] {
				used += uint64(bits.OnesCount8(v))
			}
			if err != nil {
				break
			}
		}
	}
	used = min(used, total)
	cb := uint64(f.clusterBytes)
	f.space = &fsattr.Space{Total: total * cb, Free: (total - used) * cb, Used: used * cb}
	return *f.space
}

func (f *FS) warn(why string) {
	f.mu.Lock()
	first := !f.warned[why]
	f.warned[why] = true
	f.mu.Unlock()
	if first && f.Warn != nil {
		f.Warn(why)
	}
}

const maxLinks = 40

// walk finds name (an io/fs path), following links on the way and, with
// follow, the last one too. A link off the volume is not there.
func (f *FS) walk(name string, follow bool) (*dirent, error) {
	if !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	for links := 0; ; links++ {
		e, at, rest, err := f.step(name, follow)
		if err != nil || at == "" {
			return e, err
		}
		if links == maxLinks {
			return nil, syscall.ELOOP
		}
		target, err := f.linkTarget(e)
		if err != nil {
			return nil, err
		}
		name = path.Join(path.Dir(at), target, rest)
		if path.IsAbs(target) || !fs.ValidPath(name) {
			return nil, fs.ErrNotExist
		}
	}
}

// step walks name up to its end, or to a link to follow: that link's path
// and what comes after it.
func (f *FS) step(name string, follow bool) (e *dirent, linkAt, rest string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e = &dirent{name: ".", ref: recRoot, flags: faDirectory}
	if name == "." {
		return e, "", "", nil
	}
	parts := strings.Split(name, "/")
	for i, part := range parts {
		if e.flags&faDirectory == 0 {
			return nil, "", "", syscall.ENOTDIR
		}
		d, err := f.readDir(e.ref)
		if err != nil {
			return nil, "", "", err
		}
		if e = d.lookup(f, part); e == nil {
			return nil, "", "", fs.ErrNotExist
		}
		if last := i == len(parts)-1; e.isLink() && (!last || follow) {
			return e, strings.Join(parts[:i+1], "/"), strings.Join(parts[i+1:], "/"), nil
		}
	}
	return e, "", "", nil
}
