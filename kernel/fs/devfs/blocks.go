package devfs

// blocks.go - disks as block device nodes (W42-S06): /dev/hda, /dev/sda1,
// /dev/uba with Linux's numbers, root's and group disk's (6), mode 0660, so
// blkid and lsblk -f probe them as on Linux. Each open reads at its own
// offset, seeks (SEEK_END is the disk's size), reads at an offset (pread)
// and answers the size ioctls libblkid asks. Never written through: the
// kernel's own mounts write the disks, and a second writer behind their
// backs would corrupt them; a write is EROFS.
// Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md (S06).

import (
	"encoding/binary"
	"io"
	"io/fs"
	"sync"
	"syscall"

	"burrow/kernel/block"
)

// DiskGID is group disk's id on Linux (and on Burrow's roots).
const DiskGID = 6

// RegisterBlock adds disk d as the block device called name, numbered rdev.
func (f *FS) RegisterBlock(name string, d block.Device, rdev uint64) error {
	if !fs.ValidPath(name) || name == "." {
		return &fs.PathError{Op: "register", Path: name, Err: fs.ErrInvalid}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, dup := f.devs[name]; dup || f.isDir(name) {
		return &fs.PathError{Op: "register", Path: name, Err: fs.ErrExist}
	}
	f.devs[name] = entry{dev: blockNode{d}, mode: fs.ModeDevice | 0o660, gid: DiskGID, rdev: rdev}
	return nil
}

// blockNode opens a handle with its own offset.
type blockNode struct{ d block.Device }

func (n blockNode) Read([]byte) (int, error)  { return 0, io.EOF } // never read: each open has a handle
func (n blockNode) Write([]byte) (int, error) { return 0, syscall.EROFS }
func (n blockNode) Open() (Device, error)     { return &BlockHandle{d: n.d}, nil }

// BlockHandle is one open disk node.
type BlockHandle struct {
	d   block.Device
	mu  sync.Mutex
	off int64
}

func (h *BlockHandle) size() int64 { return int64(h.d.Sectors()) * int64(h.d.SectorSize()) }

// ReadAt reads whole or partial sectors at off.
func (h *BlockHandle) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, syscall.EINVAL
	}
	if off >= h.size() {
		return 0, io.EOF
	}
	short := false
	if rest := h.size() - off; int64(len(p)) > rest {
		p, short = p[:rest], true
	}
	n, err := block.ReaderAt(h.d).ReadAt(p, off)
	if err != nil && err != io.EOF {
		return n, syscall.EIO
	}
	if short && err == nil {
		err = io.EOF
	}
	return n, err
}

func (h *BlockHandle) Read(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n, err := h.ReadAt(p, h.off)
	h.off += int64(n)
	if err == io.EOF && n > 0 {
		err = nil
	}
	return n, err
}

func (h *BlockHandle) Write([]byte) (int, error) { return 0, syscall.EROFS }

// Seek moves the handle's offset; SEEK_END is from the disk's end.
func (h *BlockHandle) Seek(off int64, whence int) (int64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch whence {
	case io.SeekCurrent:
		off += h.off
	case io.SeekEnd:
		off += h.size()
	case io.SeekStart:
	default:
		return 0, syscall.EINVAL
	}
	if off < 0 {
		return 0, syscall.EINVAL
	}
	h.off = off
	return off, nil
}

// Linux's block ioctls (linux/fs.h).
const (
	blkROGet     = 0x125e
	blkGetSize   = 0x1260
	blkSSZGet    = 0x1268
	blkIOMin     = 0x1278
	blkIOOpt     = 0x1279
	blkAlignOff  = 0x127a
	blkPBSZGet   = 0x127b
	blkGetSize64 = 0x80081272
)

// Ioctl answers the size and geometry questions; anything else is ENOTTY.
func (h *BlockHandle) Ioctl(req, arg uint64, _, out func(va uint64, b []byte) error) (int64, error) {
	var b [8]byte
	n := 4
	switch req {
	case blkGetSize64:
		binary.LittleEndian.PutUint64(b[:], uint64(h.size()))
		n = 8
	case blkGetSize: // unsigned long: 512-byte sectors
		binary.LittleEndian.PutUint64(b[:], uint64(h.size())/512)
		n = 8
	case blkSSZGet, blkPBSZGet, blkIOMin:
		binary.LittleEndian.PutUint32(b[:], uint32(h.d.SectorSize()))
	case blkROGet, blkIOOpt, blkAlignOff:
	default:
		return 0, syscall.ENOTTY
	}
	if err := out(arg, b[:n]); err != nil {
		return 0, syscall.EFAULT
	}
	return 0, nil
}
