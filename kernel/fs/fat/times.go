package fat

// times.go - setting a file's times (W29-S02: utimensat, which CPython's
// os.utime, tar and pip's unpacking call): the short entry's write date and
// time (FAT's local time in two-second steps, as packTime keeps it) and its
// last access date. The root directory has no entry, so its times stay.
// Never touches anything but the one entry. Docs: WAVE-29-python.md.

import (
	"io/fs"
	"time"

	"burrow/kernel/fsattr"
)

// Chtimes sets name's access and modification times; a zero time leaves
// that one as it is.
func (f *FS) Chtimes(name string, atime, mtime time.Time) error {
	f.lockWrite()
	defer f.unlockWrite()
	if name == "." { // the root has no entry to keep times in
		return nil
	}
	if err := f.writable("utimes", name); err != nil {
		return err
	}
	dir, base, err := f.parent("utimes", name)
	if err != nil {
		return err
	}
	d, err := f.scan(dir.first)
	if err != nil {
		return err
	}
	r := find(d, base)
	if r == nil {
		return &fs.PathError{Op: "utimes", Path: name, Err: fs.ErrNotExist}
	}
	e := append([]byte(nil), r.short...)
	now := time.Now() // fsattr.Now (FAT keeps no change time)
	atime, mtime = fsattr.NowOr(atime, now), fsattr.NowOr(mtime, now)
	if !mtime.IsZero() {
		date, tod := packTime(mtime)
		le.PutUint16(e[dirWrtDate:], date)
		le.PutUint16(e[dirWrtTime:], tod)
	}
	if !atime.IsZero() {
		date, _ := packTime(atime)
		le.PutUint16(e[dirLstAccDate:], date)
	}
	if _, err := f.disk.WriteAt(e, d.offs[r.end]); err != nil {
		return err
	}
	return f.commit()
}
