package exfat

// write.go - making, replacing and removing files and directories
// (vfs.Writable). A file's new contents go to new clusters and its entry
// set then moves to them, so after a cut it holds the old or the new; only
// a volume too full for both writes over the old. A removed file that is
// open keeps its clusters until its last handle closes. Never frees a
// cluster before the entry set that names it is gone or changed.

import (
	"io/fs"
	"syscall"
	"time"
)

// WriteFile makes name hold data, creating it or replacing its contents.
// exFAT keeps no modes.
func (f *FS) WriteFile(name string, data []byte, _ fs.FileMode, mtime time.Time) error {
	return f.change("write", name, func() error {
		p, d, base, err := f.parentOf(name)
		if err != nil {
			return err
		}
		n := d.byKey[f.up.key(base)]
		if n == nil {
			return f.create(p, d, base, attrArchive, data, mtime)
		}
		if n.isDir() {
			return syscall.EISDIR
		}
		if err := f.mapRuns(n); err != nil {
			return err
		}
		n.mtime = mtime
		n.attr |= attrArchive
		return f.replace(n, data)
	})
}

// create makes a file or directory holding data.
func (f *FS) create(p *node, d *dirState, base string, attr uint16, data []byte, t time.Time) error {
	units, err := newName(base)
	if err != nil {
		return err
	}
	f.nextID++
	n := &node{fs: f, id: f.nextID, parent: p, name: base, key: f.up.key(base), attr: attr, mtime: t, atime: t, mapped: true}
	n.set = f.newSet(units, attr, t)
	if err := f.fill(n, data); err != nil {
		return err
	}
	if err := f.insert(p, n); err != nil {
		if f.broken == nil { // no room for the name: the data's clusters go back
			f.release(n.runs)
			f.flushBitmap()
		}
		return err
	}
	d.add(n)
	f.loaded++
	return nil
}

// fill gives n, which has no clusters, new ones holding data.
func (f *FS) fill(n *node, data []byte) error {
	runs, err := f.alloc(nil, f.clustersFor(int64(len(data))))
	if err != nil {
		return err
	}
	if err := f.writeRuns(runs, data, 0); err != nil {
		return err
	}
	n.runs, n.contig = nil, false
	n.size, n.valid = int64(len(data)), int64(len(data))
	return f.adopt(n, runs)
}

// replace gives n new contents and frees the old ones' clusters.
func (f *FS) replace(n *node, data []byte) error {
	defer f.stale(n)
	if need := f.clustersFor(int64(len(data))); need == 0 || need > f.free {
		if need > f.free+countOf(n.runs) {
			return syscall.ENOSPC
		}
		n.size, n.valid = 0, 0
		if err := f.shrink(n, 0); err != nil || need == 0 {
			return err
		}
	}
	old := n.runs
	if err := f.fill(n, data); err != nil {
		return err
	}
	if err := f.writeSet(n); err != nil {
		return err
	}
	f.release(old)
	return f.flushBitmap()
}

// Mkdir makes an empty directory: one zeroed cluster (exFAT has no "." or
// ".." entries).
func (f *FS) Mkdir(name string, _ fs.FileMode, mtime time.Time) error {
	return f.change("mkdir", name, func() error {
		p, d, base, err := f.parentOf(name)
		if err != nil {
			return err
		}
		if d.byKey[f.up.key(base)] != nil {
			return fs.ErrExist
		}
		return f.create(p, d, base, attrDirectory, make([]byte, f.clusterBytes), mtime)
	})
}

// Remove deletes a file, or a directory that holds nothing.
func (f *FS) Remove(name string) error {
	return f.change("remove", name, func() error {
		p, d, base, err := f.parentOf(name)
		if err != nil {
			return err
		}
		n := d.byKey[f.up.key(base)]
		if n == nil {
			return fs.ErrNotExist
		}
		if err := f.removable(n); err != nil {
			return err
		}
		if err := f.wipe(p, n.slot, n.set); err != nil {
			return err
		}
		d.drop(n)
		f.loaded--
		return f.lose(n)
	})
}

// removable maps n's clusters, which its removal will free, and says why a
// directory cannot go.
func (f *FS) removable(n *node) error {
	if n.isDir() {
		d, err := f.load(n)
		if err != nil {
			return err
		}
		if len(d.ents) > 0 || d.odd > 0 {
			return syscall.ENOTEMPTY
		}
	}
	return f.mapRuns(n)
}

// lose ends n once its name is gone: its clusters are free now, or when the
// last handle on it closes.
func (f *FS) lose(n *node) error {
	n.gone = true
	if n.opens > 0 && !n.isDir() {
		return nil
	}
	return f.freeGone(n)
}

func (f *FS) freeGone(n *node) error {
	f.stale(n)
	f.release(n.runs)
	n.runs, n.size, n.valid = nil, 0, 0
	return f.flushBitmap()
}

// letGo closes one handle on n.
func (f *FS) letGo(n *node) error {
	f.mu.Lock()
	n.opens--
	last := n.opens == 0 && n.gone && len(n.runs) > 0
	f.mu.Unlock()
	if !last {
		return nil
	}
	return f.change("free", n.name, func() error { return f.freeGone(n) })
}
