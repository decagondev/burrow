package exfat

// change.go - what a change to the volume needs around it: the volume's
// dirty flag set before its first write and cleared by Sync once the disk
// has everything, the pages of a changed file dropped from the page cache,
// and the space a file takes. Sync is the kernel's every few seconds, at
// fsync, before a restart and at umount. A volume found dirty keeps its
// flag: only fsck.exfat may say it is whole.

import (
	"io/fs"
	"path"
	"strings"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
	"burrow/kernel/pagecache"
)

// change runs do as one change, with the volume locked.
func (f *FS) change(op, name string, do func() error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	err := f.begin()
	if err == nil {
		err = do()
	}
	if err != nil {
		if _, isPath := err.(*fs.PathError); !isPath {
			err = pathErr(op, name, err)
		}
	}
	return err
}

// begin makes the volume ready for a write.
func (f *FS) begin() error {
	switch {
	case f.disk == nil:
		return syscall.EROFS
	case f.broken != nil:
		return syscall.EIO
	case f.flags&flagDirty == 0:
		if err := f.putFlags(f.flags | flagDirty); err != nil {
			return err
		}
	}
	f.pending = true
	return nil
}

func (f *FS) putFlags(v uint16) error {
	f.flags = v
	return f.put(le.AppendUint16(nil, v), bsVolumeFlags)
}

// Sync flushes the disk and clears the dirty flag; with nothing written
// since the last one it does nothing.
func (f *FS) Sync() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.pending {
		return nil
	}
	f.pending = false // a disk that is gone is reported once
	if f.broken != nil {
		return f.broken
	}
	if err := f.disk.Flush(); err != nil {
		return err
	}
	if f.unclean {
		return nil
	}
	used := byte(uint64(f.clusters-f.free) * 100 / uint64(f.clusters))
	if err := f.put([]byte{used}, bsPercentInUse); err != nil {
		return err
	}
	if err := f.putFlags(f.flags &^ flagDirty); err != nil {
		return err
	}
	return f.disk.Flush()
}

// Space is the clusters, free and used.
func (f *FS) Space() fsattr.Space {
	f.mu.Lock()
	defer f.mu.Unlock()
	total, free := uint64(f.clusters)*uint64(f.clusterBytes), uint64(f.free)*uint64(f.clusterBytes)
	return fsattr.Space{Total: total, Free: free, Used: total - free}
}

// ReadOnly says whether the volume takes writes.
func (f *FS) ReadOnly() bool { return f.disk == nil }

// Chtimes sets name's access and modification times; a zero time leaves
// that one as it is. The root has no entry set to keep any in.
func (f *FS) Chtimes(name string, atime, mtime time.Time) error {
	return f.change("utimes", name, func() error {
		n, err := f.lookup(name)
		if err != nil || n == f.root {
			return err
		}
		now := time.Now()
		if atime = fsattr.NowOr(atime, now); !atime.IsZero() {
			n.atime = atime
		}
		if mtime = fsattr.NowOr(mtime, now); !mtime.IsZero() {
			n.mtime = mtime
		}
		return f.writeSet(n)
	})
}

// stale drops n's pages from the page cache.
func (f *FS) stale(n *node) {
	if f.cache != nil {
		f.cache.Invalidate(f.cacheFile(n))
	}
}

func (f *FS) cacheFile(n *node) pagecache.File { return pagecache.File{Vol: f.vol, ID: n.id} }

// parent finds the directory that holds name, read, and name's last element.
func (f *FS) parentOf(name string) (*node, *dirState, string, error) {
	if !fs.ValidPath(name) || name == "." {
		return nil, nil, "", syscall.EINVAL
	}
	dir, base := path.Split(name)
	if dir = strings.TrimSuffix(dir, "/"); dir == "" {
		dir = "."
	}
	p, err := f.lookup(dir)
	if err != nil {
		return nil, nil, "", err
	}
	if !p.isDir() {
		return nil, nil, "", syscall.ENOTDIR
	}
	d, err := f.load(p)
	return p, d, base, err
}
