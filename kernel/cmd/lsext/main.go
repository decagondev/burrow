// Command lsext reads an ext2, ext3 or ext4 image with the kernel's own
// code (kernel/fs/ext2, W57-S01). It runs on the host, for
// tests/regression/ext4_interop.sh. Only "replay", "churn" and "cut" write.
//
//	lsext all image        every name in byte order, one line each, as
//	                       tests/ext4/make.py writes them: mode, owner, group,
//	                       links, size, time, device, name, then the link's
//	                       target, or the SHA-256 of the content and attributes
//	lsext cat image path   print one file
//	lsext info image       kind, label, space, and what its journal held
//	lsext replay image     mount it for writing, as the kernel does, which
//	                       puts its journal's changes in their places
//	lsext churn image seed 600 random changes through the kernel's writer
//	                       (churn.go)
//	lsext cut image seed   churn, stopped as if the power went (W57-S05)
package main

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"

	"burrow/kernel/fs/ext2"
	"burrow/kernel/fsattr"
)

func main() {
	out := bufio.NewWriter(os.Stdout)
	err := run(out, os.Args[1:])
	if err = errors.Join(err, out.Flush()); err != nil {
		fmt.Fprintln(os.Stderr, "lsext:", err)
		os.Exit(1)
	}
}

func run(out io.Writer, a []string) error {
	if len(a) != 2 && !(len(a) == 3 && (a[0] == "cat" || a[0] == "churn" || a[0] == "cut")) {
		return errors.New("usage: see the comment in kernel/cmd/lsext/main.go")
	}
	switch a[0] {
	case "replay":
		return replay(out, a[1])
	case "churn", "cut":
		return churn(a[1], a[2], a[0] == "cut")
	}
	image, err := os.Open(a[1])
	if err != nil {
		return err
	}
	defer image.Close()
	f, err := ext2.Mount(image)
	if err != nil {
		return err
	}
	switch a[0] {
	case "all":
		return all(out, f)
	case "cat":
		return show(out, f, a[2])
	case "info":
		s := f.Space()
		_, err := fmt.Fprintf(out, "%s, label %q, %d bytes, %d free, %d transactions to replay\n",
			f.Kind(), f.Label, s.Total, s.Free, f.Replayed.Transactions)
		return err
	}
	return fmt.Errorf("%q is no command", a[0])
}

type disk struct{ *os.File }

func (d disk) Flush() error { return d.Sync() }

func replay(out io.Writer, name string) error {
	image, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer image.Close()
	f, err := ext2.MountRW(disk{image})
	if err != nil {
		return err
	}
	if err := f.Quiesce(); err != nil {
		return err
	}
	r := f.Replayed
	_, err = fmt.Fprintf(out, "%d transactions, %d blocks, %d orphans, written %v\n", r.Transactions, r.Blocks, r.Orphans, r.OnDisk)
	return err
}

func all(out io.Writer, f *ext2.FS) error {
	var lines []struct{ name, line string }
	err := fs.WalkDir(f, ".", func(name string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		line, err := describe(f, name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		lines = append(lines, struct{ name, line string }{name, line})
		return nil
	})
	sort.Slice(lines, func(i, j int) bool { return lines[i].name < lines[j].name })
	for _, l := range lines {
		fmt.Fprintln(out, l.line)
	}
	return err
}

func describe(f *ext2.FS, name string) (string, error) {
	info, err := f.Lstat(name)
	if err != nil {
		return "", err
	}
	a := info.Sys().(fsattr.Attr)
	line := fmt.Sprintf("%s %d %d %d %d %d %d %s", info.Mode(), a.UID, a.GID, a.Nlink, info.Size(),
		info.ModTime().UnixNano(), a.Rdev, name)
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := f.ReadLink(name)
		return line + " -> " + target, err
	}
	if info.Mode().IsRegular() {
		h := sha256.New()
		if err := show(h, f, name); err != nil {
			return "", err
		}
		line += fmt.Sprintf(" %x", h.Sum(nil))
	}
	names, err := f.Xattrs(name)
	if err != nil {
		return "", err
	}
	sort.Strings(names)
	for _, x := range names {
		v, err := f.Xattr(name, x)
		if err != nil {
			return "", err
		}
		line += fmt.Sprintf(" %s=%x", x, sha256.Sum256(v))
	}
	return line, nil
}

func show(out io.Writer, f *ext2.FS, name string) error {
	r, err := f.Open(name)
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = io.Copy(out, r)
	return err
}
