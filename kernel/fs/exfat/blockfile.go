package exfat

// blockfile.go - a file written in place (fsattr.BlockFile): writes change
// only the clusters they touch, and growing takes more, so files past 4 GiB
// cost no memory. exFAT has no holes: a longer file has all its clusters,
// but only the valid length counts as written, and a write past it zeros
// what lies between first. A write that runs out of clusters is a short one
// with ENOSPC. The order on the disk is alloc.go's.

import (
	"io/fs"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
)

type blockFile struct{ handle }

// OpenBlocks opens the regular file at name in place.
func (f *FS) OpenBlocks(name string) (fsattr.BlockFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.lookup(name)
	switch {
	case err != nil:
	case f.disk == nil:
		err = syscall.EROFS
	case n.isDir():
		err = fs.ErrInvalid
	default:
		err = f.mapRuns(n)
	}
	if err != nil {
		return nil, pathErr("open", name, err)
	}
	n.opens++
	return &blockFile{handle{f: f, n: n}}, nil
}

func (b *blockFile) Size() (int64, error) {
	b.f.mu.Lock()
	defer b.f.mu.Unlock()
	return b.n.size, nil
}

func (b *blockFile) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, syscall.EINVAL
	}
	if len(p) == 0 {
		return 0, nil
	}
	n := 0
	err := b.f.change("write", b.n.name, func() (err error) {
		n, err = b.f.writeAt(b.n, p, off)
		return err
	})
	return n, err
}

// writeAt writes p at off into n, as much as there are clusters for.
func (f *FS) writeAt(n *node, p []byte, off int64) (int, error) {
	defer f.stale(n)
	var short error
	end := off + int64(len(p))
	runs, had := n.runs, countOf(n.runs)
	if end > f.maxBytes() { // the rest could never fit
		end, short = f.maxBytes(), syscall.ENOSPC
	}
	if need := f.clustersFor(max(end, 0)); need > had {
		if room := int64(had+f.free) * f.clusterBytes; end > room {
			end, short = room, syscall.ENOSPC
		}
		if end <= off {
			return 0, syscall.ENOSPC
		}
		var err error
		if runs, err = f.alloc(runs, f.clustersFor(end)-had); err != nil {
			return 0, err
		}
	}
	if end <= off {
		return 0, syscall.ENOSPC
	}
	if err := f.zeroRuns(runs, n.valid, off); err != nil {
		return 0, err
	}
	if err := f.writeRuns(runs, p[:end-off], off); err != nil {
		return 0, err
	}
	if countOf(runs) > had {
		if err := f.adopt(n, runs); err != nil {
			return 0, err
		}
	}
	n.size, n.valid = max(n.size, end), max(n.valid, end)
	n.mtime = time.Now()
	n.attr |= attrArchive
	if err := f.writeSet(n); err != nil {
		return 0, err
	}
	return int(end - off), short
}

func (f *FS) maxBytes() int64 { return int64(f.clusters) * f.clusterBytes }

// Truncate makes the file size bytes long; a longer one reads as zeros
// from its old end on.
func (b *blockFile) Truncate(size int64) error {
	if size < 0 {
		return syscall.EINVAL
	}
	f, n := b.f, b.n
	return f.change("truncate", n.name, func() error {
		defer f.stale(n)
		if size > f.maxBytes() {
			return syscall.ENOSPC
		}
		need, had := f.clustersFor(size), countOf(n.runs)
		if need > had {
			runs, err := f.alloc(n.runs, need-had)
			if err != nil {
				return err
			}
			if err := f.adopt(n, runs); err != nil {
				return err
			}
		}
		n.size, n.valid = size, min(n.valid, size)
		n.mtime = time.Now()
		n.attr |= attrArchive
		return f.shrink(n, need)
	})
}
