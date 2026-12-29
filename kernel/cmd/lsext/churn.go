package main

// churn.go - lsext churn (W57-S04): random changes to a volume through the
// kernel's own writer, for Linux's driver to read afterwards: files whole
// and in place, cut and grown, directories, links, attributes, renames and
// removals, below churn/, and files that were on the volume already changed
// too. The same seed makes the same changes. lsext cut (S05) stops in the
// middle of it, with the last commit in the journal alone. Never stops at an error a full
// volume or a missing name explains.

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"strconv"
	"syscall"
	"time"

	"burrow/kernel/block"
	"burrow/kernel/fs/ext2"
	"burrow/kernel/fsattr"
)

type sectors struct{ *os.File }

const sectorSize = 512

func (d sectors) SectorSize() int { return sectorSize }
func (d sectors) Sectors() uint64 {
	st, err := d.Stat()
	if err != nil {
		return 0
	}
	return uint64(st.Size()) / sectorSize
}
func (d sectors) ReadSectors(lba uint64, b []byte) error {
	_, err := d.ReadAt(b, int64(lba)*sectorSize)
	return err
}
func (d sectors) WriteSectors(lba uint64, b []byte) error {
	_, err := d.WriteAt(b, int64(lba)*sectorSize)
	return err
}
func (d sectors) Flush() error { return nil }

// cached is the volume behind a write-back cache, as the kernel has it.
type cached struct {
	disk
	c *block.Cache
}

func (d cached) ReadAt(p []byte, off int64) (int, error)  { return block.ReaderAt(d.c).ReadAt(p, off) }
func (d cached) WriteAt(p []byte, off int64) (int, error) { return block.WriterAt(d.c).WriteAt(p, off) }
func (d cached) Flush() error                             { return d.c.Flush() }

func churn(name, seed string, cut bool) error {
	n, err := strconv.ParseInt(seed, 10, 64)
	if err != nil {
		return err
	}
	image, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer image.Close()
	f, err := ext2.MountRW(cached{disk{image}, block.NewWriteBackCache(sectors{image}, 8<<20, 4<<20)})
	if err != nil {
		return err
	}
	if !f.Writable() {
		return errors.New("the volume is read-only")
	}
	r := rand.New(rand.NewSource(n))
	if err := f.MkdirAs("churn", who(r, 0o755)); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	changes := 600
	if cut {
		changes = 560 // well past the last Sync
	}
	for i := range changes {
		err := step(f, r)
		if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrExist) && !errors.Is(err, syscall.ENOTEMPTY) &&
			!errors.Is(err, syscall.EISDIR) && !errors.Is(err, syscall.ENOTDIR) && !errors.Is(err, syscall.EINVAL) &&
			!errors.Is(err, syscall.EPERM) && !errors.Is(err, fs.ErrPermission) && !errors.Is(err, syscall.ENOSPC) {
			return fmt.Errorf("change %d: %w", i, err)
		}
		if i%100 == 0 {
			if err := f.Sync(); err != nil {
				return err
			}
		}
	}
	if cut { // what the cache still holds is lost with the process
		return nil
	}
	return f.Quiesce()
}

func who(r *rand.Rand, mode fs.FileMode) fsattr.New {
	return fsattr.New{Mode: mode, UID: uint32(r.Intn(3) * 40000), GID: uint32(r.Intn(3) * 40000),
		Mtime: time.Unix(int64(r.Intn(1<<31)), int64(r.Intn(1e9)))}
}

func noise(r *rand.Rand, n int) []byte {
	b := make([]byte, n)
	r.Read(b)
	return b
}

func step(f *ext2.FS, r *rand.Rand) error {
	dir := fmt.Sprintf("churn/%d", r.Intn(4))
	name := fmt.Sprintf("%s/a file called %d", dir, r.Intn(80))
	switch r.Intn(12) {
	case 0:
		return f.MkdirAs(dir, who(r, 0o750))
	case 1, 2, 3:
		return f.WriteFileAs(name, noise(r, r.Intn(150000)), who(r, 0o640))
	case 4, 5: // in place, in pieces
		old := []string{name, "big", "sparse", "in pieces", "set aside", "between"}[r.Intn(6)]
		b, err := f.OpenBlocks(old)
		if err != nil {
			return err
		}
		defer b.(interface{ Close() error }).Close()
		size, err := b.Size()
		if err != nil {
			return err
		}
		for range 1 + r.Intn(30) {
			if _, err := b.WriteAt(noise(r, 1+r.Intn(9000)), r.Int63n(size+20000)); err != nil {
				return err
			}
		}
		if r.Intn(3) == 0 {
			return b.Truncate(r.Int63n(size + 5000))
		}
		return nil
	case 6:
		return f.Remove(name)
	case 7:
		return f.Rename(name, fmt.Sprintf("churn/%d/a file called %d", r.Intn(4), r.Intn(80)))
	case 8:
		return f.Symlink(fmt.Sprintf("%0*d", 1+r.Intn(90), 7), name+" link", who(r, 0o777))
	case 9:
		return f.Link("big", name)
	case 10:
		return f.SetXattr(name, "user.churn", noise(r, r.Intn(700)), 0)
	}
	return f.Remove(fmt.Sprintf("many/a name of some length, number %d", r.Intn(12000)))
}
