package proc

// opath.go - open(2)'s O_PATH (W41-S05): a descriptor that names a file
// without opening it, for fstat, fchdir, the *at calls and
// /proc/self/fd/N. podman opens conmon's attach socket so and connects to
// /proc/self/fd/N, which keeps a socket's name under sun_path's 108
// bytes. Only search permission on the way is checked (the walk does it);
// the file itself is not opened, so a socket, a fifo or a device with no
// driver is fine. Never reads or writes: both are EBADF. readlinkat with an
// empty name reads the link such a descriptor names (O_PATH|O_NOFOLLOW;
// diffutils' --no-dereference, BUG-0195); any other descriptor is ENOENT.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S05).

import (
	"io/fs"
	"syscall"
)

const oPath = 0x200000

// openPath is openat with O_PATH, name already resolved.
func (p *Process) openPath(name string, follow bool, flags int) int64 {
	info, err := p.statPath(name, follow)
	switch {
	case err != nil:
		return errno(err)
	case isLink(info) && flags&oNofollow != 0 && flags&oDirectory != 0:
		return -int64(syscall.ENOTDIR)
	case flags&oDirectory != 0 && !info.IsDir():
		return -int64(syscall.ENOTDIR)
	}
	d := newFile(pathFile{info}, nil)
	d.setPath(name)
	d.flags = oPath | flags&oDirectory
	n, err := p.fds.add(d, 0, flags&oCloexec != 0)
	if err != nil {
		d.unref()
		return errno(err)
	}
	return int64(n)
}

// readlinkName is readlinkat's name: the link dirfd names when the name is
// empty and dirfd is an O_PATH descriptor of a link, as on Linux.
func (p *Process) readlinkName(dirfd, nameVA uint64) (string, error) {
	if s, err := p.mem.CString(nameVA, 1); err != nil || s != "" {
		return p.atNoFollow(dirfd, nameVA)
	}
	if int64(int32(dirfd)) == atFDCWD {
		return "", syscall.ENOENT
	}
	d := p.fds.get(dirfd)
	if d == nil {
		return "", syscall.EBADF
	}
	if pf, ok := d.f.(pathFile); !ok || !isLink(pf.info) {
		return "", syscall.ENOENT
	}
	return d.getPath(), nil
}

// pathFile is an O_PATH descriptor's file: its stat, nothing else.
type pathFile struct{ info fs.FileInfo }

func (f pathFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (pathFile) Read([]byte) (int, error)     { return 0, syscall.EBADF }
func (pathFile) Write([]byte) (int, error)    { return 0, syscall.EBADF }
func (pathFile) Close() error                 { return nil }
