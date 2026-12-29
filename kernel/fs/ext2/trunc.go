package ext2

// trunc.go - Truncate for a file written in place (W33-S03): a shorter file
// gives back every block past its new last one, and indirect blocks with
// nothing left under them; a longer one gets its old last block's tail
// zeroed and holes after it. Counts the blocks it frees in the inode.
// Never frees a block twice: a pointer is cleared as its block is freed.
// Docs: docs/04-plan/waves/WAVE-33-file-cache.md.

import (
	"math"
	"syscall"
)

// Truncate makes the file size bytes long.
func (b *blockFile) Truncate(size int64) error {
	if size < 0 {
		return syscall.EINVAL
	}
	return b.f.change("truncate", b.name, func() error {
		in, err := b.inode()
		if err != nil {
			return err
		}
		if err := fixed(in); err != nil && size != in.size { // W37-S04
			return err
		}
		bs := b.f.sb.blockSize
		if size > 0 {
			if _, _, err := b.f.path(uint64((size - 1) / bs)); err != nil && !in.hasExtents() || (size-1)/bs >= math.MaxUint32 {
				return syscall.EFBIG
			}
		}
		switch {
		case size < in.size:
			err = b.f.trim(in, uint64((size+bs-1)/bs))
		case size > in.size:
			err = b.f.zeroTail(in, size)
		}
		if err != nil {
			return err
		}
		in.size = size
		in.mtime, in.ctime = b.f.stamp(), b.f.stamp()
		err = b.f.putInode(in, false)
		if b.f.cache != nil {
			b.f.cache.Invalidate(b.f.cacheFile(in))
		}
		return err
	})
}

// trim frees in's blocks from index keep on (f.mu held).
func (f *FS) trim(in *inode, keep uint64) error {
	if keep == 0 {
		return f.freeData(in)
	}
	if in.hasExtents() {
		return f.trimExtents(in, keep)
	}
	freed := 0
	for i := keep; i < nDirect; i++ {
		if p := in.ptr[i]; p != 0 {
			if err := f.freeBlock(p); err != nil {
				return err
			}
			in.ptr[i] = 0
			freed++
		}
	}
	per := uint64(f.sb.blockSize / 4)
	start, span := uint64(nDirect), per // the file blocks under each indirect pointer
	for lvl := 1; lvl <= 3; lvl++ {
		slot := nDirect + lvl - 1
		if blk := in.ptr[slot]; blk != 0 {
			var n int
			var err error
			switch {
			case keep <= start:
				n, err = f.freeTree(blk, lvl)
				in.ptr[slot] = 0
			case keep < start+span:
				n, err = f.trimTable(blk, lvl, keep-start)
			}
			freed += n
			if err != nil {
				return err
			}
		}
		start, span = start+span, span*per
	}
	in.blocks512 -= uint64(freed) * uint64(f.sb.blockSize/512)
	return nil
}

func (f *FS) readTable(blk uint32) ([]uint32, error) {
	b := make([]byte, f.sb.blockSize)
	if _, err := f.r.ReadAt(b, int64(blk)*f.sb.blockSize); err != nil {
		return nil, err
	}
	t := make([]uint32, len(b)/4)
	for i := range t {
		t[i] = le.Uint32(b[4*i:])
	}
	return t, nil
}

func (f *FS) writeTable(blk uint32, t []uint32) error {
	b := make([]byte, f.sb.blockSize)
	for i, v := range t {
		le.PutUint32(b[4*i:], v)
	}
	_, err := f.disk.WriteAt(b, int64(blk)*f.sb.blockSize)
	return err
}

// freeTree frees indirect block blk, levels deep, and all below it,
// counting the blocks freed.
func (f *FS) freeTree(blk uint32, levels int) (int, error) {
	t, err := f.readTable(blk)
	if err != nil {
		return 0, err
	}
	freed := 0
	for _, c := range t {
		if c == 0 {
			continue
		}
		if levels > 1 {
			n, err := f.freeTree(c, levels-1)
			freed += n
			if err != nil {
				return freed, err
			}
		} else {
			if err := f.freeBlock(c); err != nil {
				return freed, err
			}
			freed++
		}
	}
	return freed + 1, f.freeBlock(blk)
}

// trimTable frees, under indirect block blk (levels deep), the file blocks
// from keep on (counted from blk's first), and writes blk back; keep > 0,
// so blk itself stays.
func (f *FS) trimTable(blk uint32, levels int, keep uint64) (int, error) {
	t, err := f.readTable(blk)
	if err != nil {
		return 0, err
	}
	per := uint64(f.sb.blockSize / 4)
	child := uint64(1) // file blocks under each entry
	for i := 1; i < levels; i++ {
		child *= per
	}
	freed := 0
	for i := keep / child; i < per; i++ {
		c := t[i]
		if c == 0 {
			continue
		}
		var n int
		switch at := i * child; {
		case levels == 1:
			err = f.freeBlock(c)
			n, t[i] = 1, 0
		case keep <= at:
			n, err = f.freeTree(c, levels-1)
			t[i] = 0
		default:
			n, err = f.trimTable(c, levels-1, keep-at)
		}
		freed += n
		if err != nil {
			return freed, err
		}
	}
	return freed, f.writeTable(blk, t)
}
