// Package ext2 reads the second extended file system (W19-S01): a Unix
// file system with owners, modes, symbolic and hard links and sparse
// files, which e2fsprogs creates, checks and repairs on the host. It is an
// io/fs.FS and an fs.ReadLinkFS; fs.FileInfo.Sys() is an fsattr.Attr. Since
// W57 it reads ext3 and ext4 volumes too (ADR-0021): features.go says what
// is refused and what keeps a volume read-only (ReadOnlyFeatures). Mounted with MountRW it writes
// (W19-S02, write.go); Mount never writes. Never decides permissions: it
// reports owners, kernel/proc checks them.
// Docs: docs/03-decisions/ADR-0010-ext2.md, ADR-0021-ext4.md, WAVE-19-unix.md.
package ext2

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
	"burrow/kernel/pagecache"
)

// FS is a mounted ext2 volume. It keeps the geometry, and for writing the
// superblock, the group descriptors and the bitmaps it has read; inodes,
// directories and data are read from the disk when asked for. Safe for
// concurrent use: writes are serialized, lookups share a lock.
type FS struct {
	r       io.ReaderAt
	sb      super
	tables  []int64 // byte offset of each group's inode table
	hasType bool    // directory entries carry the file's type
	Label   string

	mu      sync.RWMutex
	disk    Disk              // nil: read-only
	super   []byte            // the superblock as read; its free counts kept current
	gdt     []byte            // the group descriptors as read, kept current
	bitmaps map[uint32][]byte // bitmap blocks read so far, by block number
	dirty   map[uint32]bool   // bitmap blocks changed since the last commit
	touched map[uint32]bool   // groups whose descriptor changed since then
	log     *journal          // the volume's own, when it is written and has one (txn.go, W57-S05)
	lost    error             // why stopped (txn.go; f.mu)
	stopped atomic.Bool       // the journal could not be written: no more changes
	pending bool              // an operation since the last Sync (sync.go)
	now     func() time.Time
	cache   *pagecache.Cache // regular files read through it (W33-S01), or nil
	vol     uint64           // this volume in the cache
	changes atomic.Uint64    // operations through change (BUG-0129, file.go's refresh)
	dirIdx  dirIndexes       // directories' names in memory (dirindex.go, W45-S03)
	inodes  inodeCache       // inodes read lately (inodecache.go, BUG-0263)
	holds   holds            // block files open on each inode (orphan.go, W45-S04)
	// ReadOnlyFeatures: the volume uses a feature this package could not
	// keep consistent when writing; it must stay read-only.
	ReadOnlyFeatures bool
	orphans          []uint32 // removed while open, the newest last (orphan.go; f.mu)
	NoJournal        error    // why a volume with a journal is read-only (txn.go)
	Replayed         Replay   // what the mount found in the journal (journal.go, W57-S02)
}

// Probe says whether r starts like an ext2 (or ext3/4) volume.
func Probe(r io.ReaderAt) bool {
	var b [2]byte
	_, err := r.ReadAt(b[:], superOffset+sMagic)
	return err == nil && le.Uint16(b[:]) == magic
}

// Mount reads the superblock and the group descriptors of the volume behind r.
func Mount(r io.ReaderAt) (*FS, error) { return mount(r, nil) }

func readSuper(r io.ReaderAt) (super, []byte, error) {
	b := make([]byte, superSize)
	if _, err := r.ReadAt(b, superOffset); err != nil {
		return super{}, nil, fmt.Errorf("ext2: superblock: %w", err)
	}
	sb, err := parseSuper(b)
	return sb, b, err
}

// mount is Mount; a journal to be replayed is replayed on disk when there
// is one and the volume can be written.
func mount(r io.ReaderAt, disk Disk) (*FS, error) {
	sb, b, err := readSuper(r)
	if err != nil {
		return nil, err
	}
	var done Replay
	if sb.incompat&incompatRecover != 0 { // W57-S02
		if !sb.writable() {
			disk = nil
		}
		if r, done, err = recovered(r, disk, sb, b); err != nil {
			return nil, err
		}
		if sb, b, err = readSuper(r); err != nil { // the journal had a newer one
			return nil, err
		}
	}
	gdt, tables, err := sb.readDescs(func(b []byte, off int64) error {
		_, err := r.ReadAt(b, off)
		return err
	})
	if err != nil {
		return nil, err
	}
	f := &FS{r: r, sb: sb, tables: tables, hasType: sb.incompat&incompatFiletype != 0, Label: sb.label,
		ReadOnlyFeatures: !sb.writable(), Replayed: done, super: b, gdt: gdt,
		bitmaps: map[uint32][]byte{}, dirty: map[uint32]bool{}, touched: map[uint32]bool{}, now: time.Now}
	root, err := f.inode(rootIno)
	if err != nil || !root.isDir() {
		return nil, fmt.Errorf("ext2: the root is not a directory (%v)", err)
	}
	return f, nil
}

// errNotLink is what ReadLink says about a file that is not a link.
var errNotLink = fs.ErrInvalid

// walk resolves name (an io/fs path) from the root, following symbolic
// links on the way, and at the end too when followLast is set. A link's
// target is read relative to the link's directory, or from the volume's
// root when absolute; ".." in a target goes back along the path walked, and
// stops at the root. kernel/vfs resolves links across mounts (W19-S05);
// this is for the volume on its own.
func (f *FS) walk(name string, followLast bool) (*inode, error) {
	if !fsattr.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	root, err := f.inode(rootIno)
	if err != nil {
		return nil, err
	}
	dirs := []*inode{root} // the directories from the root to the current one
	cur, parts, links := root, split(name), 0
	for len(parts) > 0 {
		p := parts[0]
		parts = parts[1:]
		if p == "" || p == "." {
			continue
		}
		if !cur.isDir() {
			return nil, fs.ErrNotExist
		}
		if p == ".." {
			if len(dirs) > 1 {
				dirs = dirs[:len(dirs)-1]
			}
			cur = dirs[len(dirs)-1]
			continue
		}
		next, err := f.child(cur, p)
		if err != nil {
			return nil, err
		}
		if next.isLink() && (len(parts) > 0 || followLast) {
			if links++; links > maxLinks {
				return nil, syscall.ELOOP
			}
			target, err := f.linkTarget(next)
			if err != nil {
				return nil, err
			}
			if len(target) > 0 && target[0] == '/' {
				dirs = dirs[:1]
			}
			parts = append(split(target), parts...)
			cur = dirs[len(dirs)-1]
			continue
		}
		if next.isDir() {
			dirs = append(dirs, next)
		}
		cur = next
	}
	return cur, nil
}

func split(p string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(p); i++ {
		if i == len(p) || p[i] == '/' {
			out = append(out, p[start:i])
			start = i + 1
		}
	}
	return out
}

func base(name string) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '/' {
			return name[i+1:]
		}
	}
	return name
}

func pathErr(op, name string, err error) error {
	if errors.Is(err, syscall.ELOOP) || errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) {
		return &fs.PathError{Op: op, Path: name, Err: err}
	}
	return &fs.PathError{Op: op, Path: name, Err: fmt.Errorf("ext2: %w", err)}
}

// Open implements fs.FS; it follows symbolic links.
func (f *FS) Open(name string) (fs.File, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	in, err := f.walk(name, true)
	if err != nil {
		return nil, pathErr("open", name, err)
	}
	if in.isDir() { // its entries are read at the first ReadDir (BUG-0165)
		return &dir{fsys: f, info: f.info(base(name), in), ino: in.ino}, nil
	}
	fl := &file{fsys: f, in: in, name: base(name), path: name, m: newBlockMap(f, in), seen: f.changes.Load()}
	if f.cache != nil && in.isReg() {
		fl.gen = f.cache.Gen(f.cacheFile(in))
	}
	if in.isReg() {
		f.holds.add(in.ino) // BUG-0191: removed, it lives until Close (orphan.go)
		fl.held = true
	}
	return fl, nil
}

// UseCache makes regular files read through c (W33-S01): a file's pages
// are read from the disk once. Call it once, before the volume is shared.
func (f *FS) UseCache(c *pagecache.Cache) {
	f.cache, f.vol = c, c.NewVolume()
}

// cacheFile is in's name in the page cache.
func (f *FS) cacheFile(in *inode) pagecache.File {
	return pagecache.File{Vol: f.vol, ID: uint64(in.ino)}
}

// Stat implements fs.StatFS; it follows symbolic links.
func (f *FS) Stat(name string) (fs.FileInfo, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	in, err := f.walk(name, true)
	if err != nil {
		return nil, pathErr("stat", name, err)
	}
	return f.info(base(name), in), nil
}

// Lstat implements fs.ReadLinkFS: a final symbolic link is described itself.
func (f *FS) Lstat(name string) (fs.FileInfo, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	in, err := f.walk(name, false)
	if err != nil {
		return nil, pathErr("lstat", name, err)
	}
	return f.info(base(name), in), nil
}

// ReadLink implements fs.ReadLinkFS.
func (f *FS) ReadLink(name string) (string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	in, err := f.walk(name, false)
	if err != nil {
		return "", pathErr("readlink", name, err)
	}
	if !in.isLink() {
		return "", pathErr("readlink", name, errNotLink)
	}
	target, err := f.linkTarget(in)
	if err != nil {
		return "", pathErr("readlink", name, err)
	}
	return target, nil
}
