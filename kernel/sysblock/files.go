package sysblock

// files.go - a disk's and a partition's directory under
// devices/virtual/block, and the tree as an io/fs file system (Open,
// ReadLink, Lstat) for /sys's mount. Never writable.

import (
	"io"
	"io/fs"
	"path"
	"strconv"
	"time"
)

// inDevice is a name below devices/virtual/block: <disk>[/<entry>...].
func (f *FS) inDevice(p []string) (node, bool) {
	d := f.disk(p[0])
	if d == nil {
		return node{}, false
	}
	if len(p) >= 2 {
		for i := range d.Parts {
			if d.Parts[i].Name == p[1] {
				return partEntry(d, &d.Parts[i], p[2:])
			}
		}
	}
	return diskEntry(d, p[1:])
}

func u(n uint64) string { return strconv.FormatUint(n, 10) + "\n" }
func flag(b bool) string {
	if b {
		return "1\n"
	}
	return "0\n"
}

func diskEntry(d *Disk, p []string) (node, bool) {
	ss := uint64(max(d.SectorBytes, 512))
	if len(p) == 0 {
		l := []string{"dev", "device", "ext_range", "holders", "queue", "range", "removable", "ro", "size", "slaves", "stat", "uevent"}
		for _, pt := range d.Parts {
			l = append(l, pt.Name)
		}
		return dir(l), true
	}
	if len(p) == 1 {
		switch p[0] {
		case "dev":
			return file(numberOf(d, nil) + "\n"), true
		case "size":
			return file(u(d.Sectors)), true
		case "ro":
			return file(flag(d.ReadOnly)), true
		case "stat": // W47-S01: read at open
			return file(statLine(statFields(d))), true
		case "removable":
			return file(flag(d.Removable)), true
		case "range", "ext_range":
			return file(u(uint64(d.Minors))), true
		case "uevent":
			return file(lines("MAJOR="+strconv.Itoa(int(d.Major)), "MINOR="+strconv.Itoa(int(d.Minor)),
				"DEVNAME="+d.Name, "DEVTYPE=disk")), true
		case "holders", "slaves":
			return dir(nil), true
		case "queue":
			return dir([]string{"hw_sector_size", "logical_block_size", "minimum_io_size", "optimal_io_size", "physical_block_size", "rotational"}), true
		case "device":
			if d.Model == "" {
				return dir(nil), true
			}
			return dir([]string{"model"}), true
		}
		return node{}, false
	}
	if len(p) == 2 && p[0] == "queue" {
		switch p[1] {
		case "hw_sector_size", "logical_block_size", "physical_block_size", "minimum_io_size":
			return file(u(ss)), true
		case "optimal_io_size", "rotational":
			return file("0\n"), true
		}
	}
	if len(p) == 2 && p[0] == "device" && p[1] == "model" && d.Model != "" {
		return file(d.Model + "\n"), true
	}
	return node{}, false
}

func partEntry(d *Disk, pt *Part, p []string) (node, bool) {
	if len(p) == 0 {
		return dir([]string{"dev", "holders", "partition", "ro", "size", "start", "uevent"}), true
	}
	if len(p) > 1 {
		return node{}, false
	}
	switch p[0] {
	case "dev":
		return file(numberOf(d, pt) + "\n"), true
	case "size":
		return file(u(pt.Sectors)), true
	case "start":
		return file(u(pt.Start)), true
	case "partition":
		return file(u(uint64(pt.Number))), true
	case "ro":
		return file(flag(d.ReadOnly)), true
	case "uevent":
		return file(lines("MAJOR="+strconv.Itoa(int(pt.Major)), "MINOR="+strconv.Itoa(int(pt.Minor)),
			"DEVNAME="+pt.Name, "DEVTYPE=partition", "PARTN="+strconv.Itoa(pt.Number))), true
	case "holders":
		return dir(nil), true
	}
	return node{}, false
}

// maxLinks bounds following links inside the tree.
const maxLinks = 4

// Open opens name, following links in the tree.
func (f *FS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	for i := 0; i <= maxLinks; i++ {
		n, ok := f.resolve(name)
		if !ok {
			return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		}
		if n.target == "" {
			return f.open(name, n), nil
		}
		name = path.Join(path.Dir(name), n.target)
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
}

// resolve looks name up, following links met in its directories.
func (f *FS) resolve(name string) (node, bool) {
	if n, ok := f.lookup(name); ok {
		return n, true
	}
	dirName, base := path.Split(name)
	if dirName == "" {
		return node{}, false
	}
	dirName = path.Clean(dirName)
	if n, ok := f.lookup(dirName); ok && n.target != "" {
		return f.resolve(path.Join(path.Dir(dirName), n.target, base))
	}
	if real, ok := f.realDir(dirName, maxLinks); ok && real != dirName {
		return f.resolve(path.Join(real, base))
	}
	return node{}, false
}

// realDir is dir with every link in it followed (block/hda/hda1 is
// devices/virtual/block/hda/hda1).
func (f *FS) realDir(dir string, budget int) (string, bool) {
	if n, ok := f.lookup(dir); ok {
		if n.target == "" {
			return dir, true
		}
		if budget == 0 {
			return "", false
		}
		return f.realDir(path.Join(path.Dir(dir), n.target), budget-1)
	}
	parent, base := path.Split(dir)
	if parent == "" {
		return "", false
	}
	real, ok := f.realDir(path.Clean(parent), budget)
	if !ok || real == path.Clean(parent) {
		return "", false
	}
	return f.realDir(path.Join(real, base), budget)
}

// ReadLink is the target of the link called name.
func (f *FS) ReadLink(name string) (string, error) {
	n, ok := f.lookup(name)
	if !ok {
		return "", &fs.PathError{Op: "readlink", Path: name, Err: fs.ErrNotExist}
	}
	if n.target == "" {
		return "", &fs.PathError{Op: "readlink", Path: name, Err: fs.ErrInvalid}
	}
	return n.target, nil
}

// Lstat describes name without following it.
func (f *FS) Lstat(name string) (fs.FileInfo, error) {
	n, ok := f.lookup(name)
	if !ok {
		return nil, &fs.PathError{Op: "lstat", Path: name, Err: fs.ErrNotExist}
	}
	return f.info(path.Base(name), n), nil
}

func (f *FS) info(name string, n node) info {
	f.mu.RLock()
	when := f.when
	f.mu.RUnlock()
	switch {
	case n.target != "":
		return info{name, fs.ModeSymlink | 0o777, int64(len(n.target)), when}
	case n.isDir:
		return info{name, fs.ModeDir | 0o755, 0, when}
	}
	return info{name, 0o444, 4096, when} // as sysfs: a page, whatever it holds
}

func (f *FS) open(name string, n node) fs.File {
	i := f.info(path.Base(name), n)
	if n.isDir {
		return &dirFile{info: i, f: f, dir: name, names: n.list}
	}
	return &dataFile{info: i, data: n.data}
}

type info struct {
	name string
	mode fs.FileMode
	size int64
	when time.Time
}

func (i info) Name() string       { return i.name }
func (i info) Size() int64        { return i.size }
func (i info) Mode() fs.FileMode  { return i.mode }
func (i info) ModTime() time.Time { return i.when }
func (i info) IsDir() bool        { return i.mode.IsDir() }
func (i info) Sys() any           { return nil }

type dataFile struct {
	info info
	data string
	off  int
}

func (d *dataFile) Stat() (fs.FileInfo, error) { return d.info, nil }
func (d *dataFile) Close() error               { return nil }
func (d *dataFile) Read(p []byte) (int, error) {
	if d.off >= len(d.data) {
		return 0, io.EOF
	}
	n := copy(p, d.data[d.off:])
	d.off += n
	return n, nil
}

// ReadAt reads at an offset (pread, as lsblk's library does).
func (d *dataFile) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(d.data)) {
		return 0, io.EOF
	}
	n := copy(p, d.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

type dirFile struct {
	info  info
	f     *FS
	dir   string
	names []string
	next  int
}

func (d *dirFile) Stat() (fs.FileInfo, error) { return d.info, nil }
func (d *dirFile) Close() error               { return nil }
func (d *dirFile) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.dir, Err: fs.ErrInvalid}
}

func (d *dirFile) ReadDir(n int) ([]fs.DirEntry, error) {
	var out []fs.DirEntry
	for d.next < len(d.names) && (n <= 0 || len(out) < n) {
		name := d.names[d.next]
		d.next++
		if nd, ok := d.f.lookup(path.Join(d.dir, name)); ok {
			out = append(out, fs.FileInfoToDirEntry(d.f.info(name, nd)))
		}
	}
	if n > 0 && len(out) == 0 {
		return nil, io.EOF
	}
	return out, nil
}
