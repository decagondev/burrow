package fat

import (
	"io"
	"io/fs"
	"time"

	"burrow/kernel/fsattr"
	"burrow/kernel/pagecache"
)

type fileInfo struct{ e *entry }

func (i fileInfo) Name() string       { return i.e.name }
func (i fileInfo) Size() int64        { return i.e.size }
func (i fileInfo) ModTime() time.Time { return i.e.modTime }
func (i fileInfo) IsDir() bool        { return i.e.dir }
func (i fileInfo) Sys() any           { return nil }

// Mode is what Linux's vfat shows with its default umask=022 (W19-S04):
// FAT keeps no modes, so every file may be run (the kernel now checks
// execute permission: the Qt and X disks hold programs) and only root,
// who owns everything here, may write.
func (i fileInfo) Mode() fs.FileMode {
	if i.e.dir {
		return fs.ModeDir | 0o755
	}
	return 0o755
}

// file reads through the cluster chain it resolved at Open.
type file struct {
	own      *fsattr.Owned // BUG-0289: as mount(2) named them, nil for root's
	fsys     *FS
	e        *entry
	clusters []uint32
	off      int64
	gen      pagecache.Gen // the volume's generation in the page cache at open (W33-S01)
}

func (f *file) Stat() (fs.FileInfo, error) { return shown(f.e.info(), f.own), nil }
func (f *file) Close() error               { return nil }

func (f *file) Read(p []byte) (int, error) {
	n, err := f.ReadAt(p, f.off)
	f.off += int64(n)
	return n, err
}

// ReadAt reads through the page cache when the volume has one (W33-S01):
// a FAT file is named there by its first cluster, and any write to the
// volume starts a new generation of all its files (lockWrite).
func (f *file) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, &fs.PathError{Op: "read", Path: f.e.name, Err: fs.ErrInvalid}
	}
	if c := f.fsys.cache; c != nil && f.e.first != 0 {
		return c.ReadAt(f.fsys.cacheFile(f.e), f.gen, diskReader{f}, f.e.size, p, off)
	}
	return f.readDisk(p, off)
}

// CachedPage holds the file's page at off in the page cache for a mapping
// (W33-S02): proc maps that frame instead of a copy, and gives it back
// with the cache's Unpin. pagecache.ErrNoPage: map a copy instead.
func (f *file) CachedPage(off int64) (*pagecache.Cache, uint64, error) {
	c := f.fsys.cache
	if c == nil || f.e.first == 0 {
		return nil, 0, pagecache.ErrNoPage
	}
	pa, err := c.Pin(f.fsys.cacheFile(f.e), f.gen, diskReader{f}, f.e.size, off)
	return c, pa, err
}

// CachedRun pins the pages from off on that the page cache has already
// (BUG-0275; pagecache.PinPresent); it never waits.
func (f *file) CachedRun(off int64, pas []uint64, _ bool) *pagecache.Cache {
	c := f.fsys.cache
	if c == nil || f.e.first == 0 {
		return nil
	}
	c.PinPresent(f.fsys.cacheFile(f.e), f.gen, f.e.size, off, pas)
	return c
}

// diskReader is a file's reads from the disk, the page cache's source.
type diskReader struct{ f *file }

func (r diskReader) ReadAt(p []byte, off int64) (int, error) { return r.f.readDisk(p, off) }

// readDisk reads a run of clusters that lie in a row on the disk at once
// (W15-S05: one disk read per 512-byte cluster made a 15 MB program take
// 11 s to load), so a file written in one go costs one read.
func (f *file) readDisk(p []byte, off int64) (int, error) {
	done := 0
	cb := f.fsys.clusterBytes
	for done < len(p) && off < f.e.size {
		i := off / cb
		c := f.clusters[i]
		in := off % cb
		want := min(int64(len(p)-done), f.e.size-off)
		run := int64(1) // clusters from c on that follow each other on the disk
		for run*cb-in < want && i+run < int64(len(f.clusters)) && f.clusters[i+run] == c+uint32(run) {
			run++
		}
		n := min(want, run*cb-in)
		if _, err := f.fsys.r.ReadAt(p[done:done+int(n)], f.fsys.dataStart+int64(c-2)*cb+in); err != nil {
			return done, err
		}
		done += int(n)
		off += n
	}
	if done < len(p) {
		return done, io.EOF
	}
	return done, nil
}

func (f *file) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += f.off
	case io.SeekEnd:
		offset += f.e.size
	}
	if offset < 0 {
		return 0, &fs.PathError{Op: "seek", Path: f.e.name, Err: fs.ErrInvalid}
	}
	f.off = offset
	return offset, nil
}

type dir struct {
	own  *fsattr.Owned // BUG-0289: as mount(2) named them, nil for root's
	e    *entry
	ents []*entry
	next int
}

func (d *dir) Stat() (fs.FileInfo, error) { return shown(d.e.info(), d.own), nil }
func (d *dir) Close() error               { return nil }
func (d *dir) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.e.name, Err: fs.ErrInvalid}
}

// ReadDir follows fs.ReadDirFile, in on-disk order.
func (d *dir) ReadDir(n int) ([]fs.DirEntry, error) {
	left := d.ents[d.next:]
	if n > 0 && len(left) == 0 {
		return nil, io.EOF
	}
	if n <= 0 || n > len(left) {
		n = len(left)
	}
	out := make([]fs.DirEntry, n)
	for i, e := range left[:n] {
		out[i] = fs.FileInfoToDirEntry(shown(e.info(), d.own))
	}
	d.next += n
	return out, nil
}
