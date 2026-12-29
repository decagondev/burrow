package exfat

// helpers_test.go - a disk in memory that remembers its writes, and a
// check of a whole volume that trusts nothing but the bytes: what
// fsck.exfat does, for hosts without it and for every moment of a power
// cut.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"burrow/kernel/fsattr"
)

var when = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)

const sectorSize = 512

// write is one sector's write, as a disk does them: whole or not at all.
type write struct {
	off  int64
	data []byte
}

type memDisk struct {
	b   []byte
	log *[]write // what was written, in order, when not nil
}

func (m *memDisk) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off+int64(len(p)) > int64(len(m.b)) {
		return 0, errors.New("read out of range")
	}
	return copy(p, m.b[off:]), nil
}

func (m *memDisk) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 || off+int64(len(p)) > int64(len(m.b)) {
		return 0, errors.New("write out of range")
	}
	for done := 0; done < len(p); {
		at := off + int64(done)
		n := min(len(p)-done, int(sectorSize-at%sectorSize))
		if m.log != nil {
			*m.log = append(*m.log, write{at, append([]byte(nil), p[done:done+n]...)})
		}
		copy(m.b[at:], p[done:done+n])
		done += n
	}
	return len(p), nil
}

func (m *memDisk) Flush() error { return nil }

func volume(t testing.TB, sizeBytes, clusterBytes int64) (*FS, *memDisk) {
	t.Helper()
	d := &memDisk{b: make([]byte, sizeBytes)}
	must(t, Format(d, sizeBytes, Options{Label: "TESTDISK", ClusterBytes: clusterBytes}))
	f, err := MountRW(d)
	must(t, err)
	return f, d
}

// verify mounts the image afresh and checks that every cluster a file or
// directory has is marked in the bitmap and is nobody else's (twins: two
// names may be one moved file), that no set is damaged, and that the free
// count is right. It returns the clusters marked and in no file, and whether
// a directory has something past its end marker, where nobody looks.
func verify(img []byte, twins bool) (lost int, junk bool, err error) {
	f, err := Mount(bytes.NewReader(img))
	if err != nil {
		return 0, false, err
	}
	owner := map[uint32]string{}
	claim := func(name string, runs []run) error {
		for _, r := range runs {
			for c := r.first; c < r.first+r.n; c++ {
				if o, used := owner[c]; used && !twins {
					return fmt.Errorf("cluster %d is in %q and in %q", c, o, name)
				}
				if !f.taken(c - firstCluster) {
					return fmt.Errorf("cluster %d of %q is free in the bitmap", c, name)
				}
				owner[c] = name
			}
		}
		return nil
	}
	if err := errors.Join(claim("bitmap", f.bmRuns), claim("root", f.root.runs)); err != nil {
		return 0, false, err
	}
	var walk func(n *node, name string) error
	walk = func(n *node, name string) error {
		d, err := f.load(n)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if d.odd > 0 {
			return fmt.Errorf("%s: %d damaged sets", name, d.odd)
		}
		junk = junk || d.junk
		for _, c := range d.ents {
			if err := f.mapRuns(c); err != nil {
				return fmt.Errorf("%s/%s: %w", name, c.name, err)
			}
			if err := claim(name+"/"+c.name, c.runs); err != nil {
				return err
			}
			if c.isDir() {
				if err := walk(c, name+"/"+c.name); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(f.root, ""); err != nil {
		return 0, false, err
	}
	upcaseClusters := int(f.clustersFor(int64(len(encodeUpcase()))))
	return int(f.clusters-f.free) - len(owner) - upcaseClusters, junk, nil
}

func mustVerify(t *testing.T, d *memDisk, what string) {
	t.Helper()
	lost, junk, err := verify(d.b, false)
	if err != nil || lost != 0 || junk {
		t.Fatalf("%s: %v, %d clusters lost, junk %v", what, err, lost, junk)
	}
	fsck(t, d.b, what)
}

// fsckTool is fsck.exfat, "" without one (BURROW_EXFAT_REQUIRED: there must
// be).
func fsckTool(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"fsck.exfat", "/usr/sbin/fsck.exfat"} {
		if tool, err := exec.LookPath(name); err == nil {
			return tool
		}
	}
	if os.Getenv("BURROW_EXFAT_REQUIRED") != "" {
		t.Fatal("no fsck.exfat")
	}
	return ""
}

// fsck runs fsck.exfat -n on the image, where there is one.
func fsck(t *testing.T, img []byte, what string) {
	t.Helper()
	tool := fsckTool(t)
	if tool == "" {
		return
	}
	name := filepath.Join(t.TempDir(), "img")
	must(t, os.WriteFile(name, img, 0o600))
	if out, err := exec.Command(tool, "-n", name).CombinedOutput(); err != nil {
		t.Fatalf("%s: fsck.exfat: %v\n%s", what, err, out)
	}
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func mustRead(t testing.TB, f fs.FS, name string) []byte {
	t.Helper()
	b, err := fs.ReadFile(f, name)
	must(t, err)
	return b
}

// blocks opens name in place until the test ends.
func blocks(t testing.TB, f *FS, name string) fsattr.BlockFile {
	t.Helper()
	b, err := f.OpenBlocks(name)
	must(t, err)
	t.Cleanup(func() { b.(io.Closer).Close() })
	return b
}
