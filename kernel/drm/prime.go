package drm

// prime.go - a buffer as a descriptor (Linux's dma-buf): handed to another
// program over a socket, it opens the same memory there. The descriptor can
// be mapped, seeked to learn its size, and asked for the fences of the work
// still to come on it.

import (
	"io"
	"syscall"

	"burrow/kernel/fs/devfs"
)

// DmaBuf is such a descriptor's file.
type DmaBuf struct{ o *Object }

func (c *Client) primeExport(q *PrimeHandle, u devfs.Caller) error {
	if q.Flags&^(Cloexec|Rdwr) != 0 {
		return syscall.EINVAL
	}
	o := c.Object(q.Handle)
	if o == nil {
		return syscall.ENOENT
	}
	fd, err := u.Install(&DmaBuf{o}, "dmabuf", q.Flags&Cloexec != 0, q.Flags&Rdwr == 0) // Close gives the reference back
	q.Fd = fd
	return err
}

func (c *Client) primeImport(q *PrimeHandle, u devfs.Caller) error {
	f, release := u.File(q.Fd)
	if f == nil {
		return syscall.EBADF
	}
	defer release()
	b, ok := f.(*DmaBuf)
	if !ok || b.o.Dev != c.d { // another card's memory: none of our drivers can use it
		return syscall.EINVAL
	}
	h, err := c.Handle(b.o)
	q.Handle = h
	return err
}

func (b *DmaBuf) Read([]byte) (int, error)  { return 0, syscall.EINVAL }
func (b *DmaBuf) Write([]byte) (int, error) { return 0, syscall.EINVAL }
func (b *DmaBuf) Close() error              { b.o.Unref(); return nil }

// Seek answers only the two questions Linux does: the size, and the start.
func (b *DmaBuf) Seek(off int64, whence int) (int64, error) {
	switch {
	case off != 0:
	case whence == io.SeekEnd:
		return b.o.Bytes, nil
	case whence == io.SeekStart:
		return 0, nil
	}
	return 0, syscall.EINVAL
}

// MapBuffer maps it from its start.
func (b *DmaBuf) MapBuffer(off, n uint64) (any, error) {
	if off != 0 || n > uint64(b.o.Bytes) {
		return nil, syscall.EINVAL
	}
	return b.o.Mem, nil
}

// Poll: readable when nobody still writes it, writable when nobody uses it.
func (b *DmaBuf) Poll() (int16, <-chan struct{}) {
	const in, out = 0x1, 0x4
	writes, all := b.o.Resv.fences(false), b.o.Resv.fences(true)
	rev := int16(0)
	if done(writes) {
		rev |= in
	}
	if done(all) {
		rev |= out
	}
	return rev, anyDone(all)
}

// IoctlFor answers the dma-buf's requests (<linux/dma-buf.h>).
func (b *DmaBuf) IoctlFor(req, arg uint64, u devfs.Caller) (int64, error) {
	switch req {
	case ioDmaBufSync:
		return 0, with(arg, u, false, func(q *DmaBufSync) error {
			if q.Flags&^(DmaBufSyncRead|DmaBufSyncWrite|DmaBufSyncEnd) != 0 || q.Flags&(DmaBufSyncRead|DmaBufSyncWrite) == 0 {
				return syscall.EINVAL
			}
			if q.Flags&DmaBufSyncEnd != 0 {
				return nil // caches are the hardware's here
			}
			return waitAll(b.o.Resv.fences(q.Flags&DmaBufSyncWrite != 0), u)
		})
	case ioDmaBufSetNameA, ioDmaBufSetNameB:
		return 0, nil
	case ioDmaBufExportSyncFile:
		return 0, with(arg, u, true, func(q *DmaBufExportSyncFile) (err error) {
			if q.Flags&^(DmaBufSyncRead|DmaBufSyncWrite) != 0 || q.Flags == 0 {
				return syscall.EINVAL
			}
			q.Fd, err = u.Install(&SyncFile{Name: "dmabuf", fences: b.o.Resv.fences(q.Flags&DmaBufSyncWrite != 0)}, "sync_file", true, false)
			return err
		})
	case ioDmaBufImportSyncFile:
		return 0, with(arg, u, false, func(q *DmaBufImportSyncFile) error {
			if q.Flags&^(DmaBufSyncRead|DmaBufSyncWrite) != 0 || q.Flags == 0 {
				return syscall.EINVAL
			}
			fences, err := fencesOf(q.Fd, u)
			for _, f := range fences {
				b.o.Resv.Add(f, q.Flags&DmaBufSyncWrite != 0)
			}
			return err
		})
	}
	return 0, syscall.ENOTTY
}
