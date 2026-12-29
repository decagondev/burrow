package ntfs

// opendir.go - an open directory (fs.ReadDirFile) over what dir.go read.

import (
	"io"
	"io/fs"
)

// dir is an open directory, read at its first ReadDir.
type dir struct {
	f      *FS
	e      *dirent
	info   fileInfo
	ents   []*dirent
	listed bool
	next   int
}

func (d *dir) Stat() (fs.FileInfo, error) { return d.info, nil }
func (d *dir) Close() error               { return nil }
func (d *dir) Read([]byte) (int, error)   { return 0, pathErr("read", d.info.name, fs.ErrInvalid) }

// entry is a name as a listing gives it; its info is read when asked for.
type entry struct {
	f *FS
	e *dirent
}

func (d entry) Name() string               { return d.e.name }
func (d entry) IsDir() bool                { return d.Type().IsDir() }
func (d entry) Info() (fs.FileInfo, error) { return d.f.info(d.e) }
func (d entry) String() string             { return fs.FormatDirEntry(d) }
func (d entry) Type() fs.FileMode {
	switch {
	case d.e.isLink():
		return fs.ModeSymlink
	case d.e.flags&faDirectory != 0:
		return fs.ModeDir
	}
	return 0
}

// ReadDir follows fs.ReadDirFile, in the volume's order, which is sorted.
func (d *dir) ReadDir(n int) ([]fs.DirEntry, error) {
	if !d.listed {
		d.f.mu.Lock()
		st, err := d.f.readDir(d.e.ref)
		d.f.mu.Unlock()
		if err != nil {
			return nil, pathErr("readdir", d.info.name, err)
		}
		d.ents, d.listed = st.ents, true
	}
	left := d.ents[d.next:]
	if n > 0 && len(left) == 0 {
		return nil, io.EOF
	}
	if n <= 0 || n > len(left) {
		n = len(left)
	}
	out := make([]fs.DirEntry, n)
	for i, e := range left[:n] {
		out[i] = entry{d.f, e}
	}
	d.next += n
	return out, nil
}
