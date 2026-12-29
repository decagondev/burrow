// Command mkexfat makes an exFAT image and changes one with the kernel's own
// code (kernel/fs/exfat, W56-S03). It runs on the host: the Makefile builds
// the smoke's stick with it, and tests/regression/exfat_interop.sh checks
// both ways against exfatprogs.
//
//	mkexfat [-label name] [-size MiB] format image   an empty volume (a sparse file)
//	mkexfat ls image                                 every file with its size
//	mkexfat cat image path                           print one file
//	mkexfat tail image path bytes                    its last bytes
//	mkexfat put image path file                      write a file, in place, a piece at a time
//	mkexfat append image path file                   add to a file's end
//	mkexfat -size MiB grow image path                make a file that long
//	mkexfat mkdir | rm image path
//	mkexfat mv image old new
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"time"

	"burrow/kernel/fs/exfat"
)

var (
	label   = flag.String("label", "BURROW", "volume label (11 characters at most)")
	sizeMiB = flag.Int64("size", 64, "size in MiB")
)

// command is what one does with a volume, and how many words it takes.
type command struct {
	words  int
	writes bool
	do     func(f *exfat.FS, a []string) error
}

var commands = map[string]command{
	"ls":     {0, false, func(f *exfat.FS, _ []string) error { return list(f) }},
	"cat":    {1, false, func(f *exfat.FS, a []string) error { return show(f, a[0], 0) }},
	"tail":   {2, false, tail},
	"put":    {2, true, func(f *exfat.FS, a []string) error { return put(f, a[0], a[1], false) }},
	"append": {2, true, func(f *exfat.FS, a []string) error { return put(f, a[0], a[1], true) }},
	"grow":   {1, true, func(f *exfat.FS, a []string) error { return grow(f, a[0], *sizeMiB<<20) }},
	"mkdir":  {1, true, func(f *exfat.FS, a []string) error { return f.Mkdir(a[0], 0, time.Now()) }},
	"rm":     {1, true, func(f *exfat.FS, a []string) error { return f.Remove(a[0]) }},
	"mv":     {2, true, func(f *exfat.FS, a []string) error { return f.Rename(a[0], a[1]) }},
}

func main() {
	flag.Parse()
	if err := run(flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "mkexfat:", err)
		os.Exit(1)
	}
}

func run(a []string) error {
	if len(a) == 2 && a[0] == "format" {
		return format(a[1], *sizeMiB<<20, *label)
	}
	if len(a) < 2 || commands[a[0]].do == nil || commands[a[0]].words != len(a)-2 {
		return errors.New("usage: see the comment in kernel/cmd/mkexfat/main.go")
	}
	c := commands[a[0]]
	mode := os.O_RDONLY
	if c.writes {
		mode = os.O_RDWR
	}
	file, err := os.OpenFile(a[1], mode, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	var f *exfat.FS
	if c.writes {
		f, err = exfat.MountRW(imageDisk{file})
	} else {
		f, err = exfat.Mount(file)
	}
	if err != nil {
		return err
	}
	if err := c.do(f, a[2:]); err != nil {
		return err
	}
	return f.Sync()
}

func format(image string, size int64, label string) error {
	f, err := os.Create(image)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil {
		return err
	}
	return exfat.Format(f, size, exfat.Options{Label: label, Serial: 0x42555257})
}

// imageDisk is an image file as an exfat.Disk. A megabyte of zeros over a
// megabyte of zeros is not written, so a big empty file stays a hole in the
// image.
type imageDisk struct{ *os.File }

func (d imageDisk) Flush() error { return d.Sync() }

func (d imageDisk) WriteAt(p []byte, off int64) (int, error) {
	if len(p) == 1<<20 && zero(p) {
		old := make([]byte, len(p))
		if n, _ := d.File.ReadAt(old, off); n == len(p) && zero(old) {
			return len(p), nil
		}
	}
	return d.File.WriteAt(p, off)
}

func zero(p []byte) bool {
	for _, b := range p {
		if b != 0 {
			return false
		}
	}
	return true
}

func list(f *exfat.FS) error {
	return fs.WalkDir(f, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			fmt.Printf("%s\t%d\n", p, info.Size())
		}
		return err
	})
}

func tail(f *exfat.FS, a []string) error {
	n, err := strconv.ParseInt(a[1], 10, 64)
	if err != nil {
		return err
	}
	return show(f, a[0], n)
}

// show prints a file, or its last bytes.
func show(f *exfat.FS, name string, last int64) error {
	r, err := f.Open(name)
	if err != nil {
		return err
	}
	defer r.Close()
	if last > 0 {
		if _, err := r.(io.Seeker).Seek(-last, io.SeekEnd); err != nil {
			return err
		}
	}
	_, err = io.Copy(os.Stdout, r)
	return err
}

// put writes from's bytes as the kernel's open files do: the file made
// empty, then written in place.
func put(f *exfat.FS, name, from string, add bool) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if !add {
		if err := f.WriteFile(name, nil, 0, time.Now()); err != nil {
			return err
		}
	}
	b, err := f.OpenBlocks(name)
	if err != nil {
		return err
	}
	at, err := b.Size()
	const pieceBytes = 64 << 10
	for err == nil && len(data) > 0 {
		n := min(len(data), pieceBytes)
		_, err = b.WriteAt(data[:n], at)
		data, at = data[n:], at+int64(n)
	}
	return err
}

func grow(f *exfat.FS, name string, size int64) error {
	if err := f.WriteFile(name, nil, 0, time.Now()); err != nil {
		return err
	}
	b, err := f.OpenBlocks(name)
	if err != nil {
		return err
	}
	return b.Truncate(size)
}
