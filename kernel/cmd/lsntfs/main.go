// Command lsntfs reads an NTFS image with the kernel's own code
// (kernel/fs/ntfs, W56-S04). It runs on the host, for
// tests/regression/ntfs_interop.sh. There is no way to write with it.
//
//	lsntfs ls image         every file with its size, every link with its target
//	lsntfs sum image        every file's SHA-256, as sha256sum prints it, by name;
//	                        a file that is refused is "refused  name"
//	lsntfs cat image path   print one file
//	lsntfs info image       label, state and space
package main

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"

	"burrow/kernel/fs/ntfs"
)

func main() {
	out := bufio.NewWriter(os.Stdout)
	err := run(out, os.Args[1:])
	if err = errors.Join(err, out.Flush()); err != nil {
		fmt.Fprintln(os.Stderr, "lsntfs:", err)
		os.Exit(1)
	}
}

func run(out io.Writer, a []string) error {
	if len(a) != 2 && !(len(a) == 3 && a[0] == "cat") {
		return errors.New("usage: see the comment in kernel/cmd/lsntfs/main.go")
	}
	image, err := os.Open(a[1])
	if err != nil {
		return err
	}
	defer image.Close()
	f, err := ntfs.Mount(image)
	if err != nil {
		return err
	}
	f.Warn = func(msg string) { fmt.Fprintln(os.Stderr, "lsntfs:", msg) }
	switch a[0] {
	case "ls":
		return list(out, f)
	case "sum":
		return sum(out, f)
	case "cat":
		return show(out, f, a[2])
	case "info":
		s := f.Space()
		_, err := fmt.Fprintf(out, "label %q, unclean %v, %d bytes, %d free\n", f.Label, f.Unclean(), s.Total, s.Free)
		return err
	}
	return fmt.Errorf("%q is no command", a[0])
}

func list(out io.Writer, f *ntfs.FS) error {
	return fs.WalkDir(f, ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		if e.Type()&fs.ModeSymlink != 0 {
			target, err := f.ReadLink(name)
			fmt.Fprintf(out, "%12s %s -> %s\n", "link", name, target)
			return err
		}
		info, err := e.Info()
		if err == nil {
			fmt.Fprintf(out, "%12d %s\n", info.Size(), name)
		}
		return err
	})
}

func sum(out io.Writer, f *ntfs.FS) error {
	return fs.WalkDir(f, ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		h := sha256.New()
		err = show(h, f, name)
		if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EOPNOTSUPP) {
			fmt.Fprintf(out, "refused  %s\n", name)
			return nil
		}
		if err == nil {
			fmt.Fprintf(out, "%x  %s\n", h.Sum(nil), name)
		}
		return err
	})
}

func show(out io.Writer, f *ntfs.FS, name string) error {
	r, err := f.Open(name)
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = io.Copy(out, r)
	return err
}
