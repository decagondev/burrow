package overlay_test

// overlay_test.go - overlayfs's rules as Linux's overlay keeps them
// (W41-S03), on layers in a memfs: a lookup through the layers, a merged
// listing without whiteouts, an opaque directory, copy-up keeping owner,
// mode, times and attributes, whiteouts on removal, a directory made again
// opaque, renames (EXDEV for a lower directory), a read-only overlay, and
// inode numbers marked by layer. user/overlaytest checks the same on the
// host's Linux and on Burrow.

import (
	"errors"
	"io"
	"io/fs"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/fs/overlay"
	"burrow/kernel/fsattr"
)

var when = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)

func as(uid uint32, mode fs.FileMode) fsattr.New {
	return fsattr.New{UID: uid, GID: uid, Mode: mode, Mtime: when}
}

// layers makes l1 (the higher lower), l2, up and wk in a memfs.
func layers(t *testing.T) *memfs.FS {
	t.Helper()
	m := memfs.New()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"l1", "l2", "up", "wk", "l2/d", "l1/d", "l2/dir2", "l1/sub", "l2/o", "up/o"} {
		must(m.MkdirAs(d, as(0, 0o755)))
	}
	for name, data := range map[string]string{"l2/a": "a2", "l2/d/x": "x2", "l2/d/y": "y2", "l2/gone": "g",
		"l2/dir2/z": "z", "l1/a": "a1", "l1/d/x": "x1", "l1/d/w": "w1", "l1/f1": "f1", "l1/sub/s": "s", "l2/o/z": "z"} {
		must(m.WriteFileAs(name, []byte(data), as(1000, 0o640)))
	}
	must(m.MakeDeviceAs("l1/gone", as(0, fs.ModeCharDevice), 0)) // l1 hides l2's gone
	must(m.SetXattr("l1/a", "user.k", []byte("v"), 0))
	must(m.SetXattr("up/o", "trusted.overlay.opaque", []byte("y"), 0))
	must(m.Symlink("a", "l1/ln", as(1000, 0o777)))
	return m
}

func mount(t *testing.T, m *memfs.FS, upper bool) *overlay.FS {
	t.Helper()
	c := overlay.Config{Lowers: []string{"l1", "l2"}}
	if upper {
		c.Upper, c.Work = "up", "wk"
	}
	o, err := overlay.New(m, c)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func read(t *testing.T, f fs.FS, name string) string {
	t.Helper()
	b, err := fs.ReadFile(f, name)
	if err != nil {
		return "error: " + errText(err)
	}
	return string(b)
}

func errText(err error) string {
	for _, e := range []error{fs.ErrNotExist, syscall.ENOTEMPTY, syscall.EXDEV, syscall.EROFS, syscall.EPERM, syscall.ENODATA, fs.ErrExist} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return err.Error()
}

func list(t *testing.T, o *overlay.FS, dir string) string {
	t.Helper()
	es, err := o.ReadDir(dir)
	if err != nil {
		return "error: " + errText(err)
	}
	var n []string
	for _, e := range es {
		n = append(n, e.Name())
	}
	sort.Strings(n)
	return strings.Join(n, " ")
}

func TestLookupAndListing(t *testing.T) {
	m := layers(t)
	o := mount(t, m, true)
	for _, c := range [][2]string{
		{read(t, o, "a"), "a1"}, {read(t, o, "d/x"), "x1"}, {read(t, o, "d/y"), "y2"},
		{read(t, o, "gone"), "error: " + fs.ErrNotExist.Error()}, {read(t, o, "ln"), "a1"},
		{list(t, o, "."), "a d dir2 f1 ln o sub"}, {list(t, o, "d"), "w x y"},
		{list(t, o, "o"), ""}, // up/o is opaque: l2's o/z is hidden
	} {
		if c[0] != c[1] {
			t.Errorf("got %q, want %q", c[0], c[1])
		}
	}
	la, _ := o.Lstat("a")
	ld, _ := o.Lstat("d/y")
	a1, _ := fsattr.Of(la)
	a2, _ := fsattr.Of(ld)
	if a1.Ino>>56 != 1 || a2.Ino>>56 != 2 {
		t.Errorf("inode numbers %#x %#x: want layers 1 and 2 in the top byte", a1.Ino, a2.Ino)
	}
}

func TestCopyUpKeepsWhatTheFileHad(t *testing.T) {
	m := layers(t)
	o := mount(t, m, true)
	if err := o.Chmod("a", 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := m.Lstat("up/a")
	if err != nil {
		t.Fatalf("no copy in the upper layer: %v", err)
	}
	a, _ := fsattr.Of(info)
	if info.Mode().Perm() != 0o600 || a.UID != 1000 || !info.ModTime().Equal(when) || read(t, m, "up/a") != "a1" {
		t.Errorf("copy: mode %v uid %d mtime %v data %q", info.Mode(), a.UID, info.ModTime(), read(t, m, "up/a"))
	}
	if v, err := m.Xattr("up/a", "user.k"); err != nil || string(v) != "v" {
		t.Errorf("the copy's user.k: %q, %v", v, err)
	}
	if read(t, m, "l1/a") != "a1" {
		t.Error("the lower file changed")
	}
	if err := o.WriteFileAs("d/y", []byte("new"), as(0, 0o644)); err != nil {
		t.Fatal(err)
	}
	if read(t, o, "d/y") != "new" || read(t, m, "l2/d/y") != "y2" {
		t.Errorf("d/y: overlay %q, lower %q", read(t, o, "d/y"), read(t, m, "l2/d/y"))
	}
	if es, _ := fs.ReadDir(m, "wk/work"); len(es) != 0 {
		t.Errorf("the work directory keeps %d entries", len(es))
	}
	if err := o.Lchown("ln", 5, 5); err != nil || read(t, o, "ln") != "a1" {
		t.Errorf("lchown of a lower link: %v, reads %q", err, read(t, o, "ln"))
	}
}

func TestWhiteoutsAndOpaqueDirectories(t *testing.T) {
	m := layers(t)
	o := mount(t, m, true)
	if err := o.Remove("d/y"); err != nil {
		t.Fatal(err)
	}
	if info, err := m.Lstat("up/d/y"); err != nil || info.Mode()&fs.ModeCharDevice == 0 {
		t.Errorf("no whiteout for d/y: %v", err)
	}
	if got := list(t, o, "d"); got != "w x" {
		t.Errorf("d: %q", got)
	}
	if err := o.Remove("dir2"); !errors.Is(err, syscall.ENOTEMPTY) {
		t.Errorf("rmdir of a non-empty lower directory: %v", err)
	}
	if err := o.Remove("dir2/z"); err != nil {
		t.Fatal(err)
	}
	if err := o.Remove("dir2"); err != nil {
		t.Fatalf("rmdir of an emptied lower directory: %v", err)
	}
	if got := list(t, o, "."); strings.Contains(got, "dir2") {
		t.Errorf("dir2 still listed: %q", got)
	}
	if err := o.MkdirAs("dir2", as(0, 0o755)); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Xattr("up/dir2", "trusted.overlay.opaque"); string(v) != "y" || list(t, o, "dir2") != "" {
		t.Errorf("dir2 made again: opaque %q, lists %q", v, list(t, o, "dir2"))
	}
	if _, err := o.Xattr("dir2", "trusted.overlay.opaque"); !errors.Is(err, syscall.EOPNOTSUPP) {
		t.Errorf("the overlay's own attribute shows: %v", err)
	}
	if n, _ := o.Xattrs("dir2"); len(n) != 0 {
		t.Errorf("listed: %q", n)
	}
	if err := o.SetXattr("a", "trusted.overlay.x", nil, 0); !errors.Is(err, syscall.EOPNOTSUPP) {
		t.Errorf("setting the overlay's own attribute: %v", err)
	}
	if err := o.WriteFileAs("gone", []byte("back"), as(0, 0o644)); err != nil || read(t, o, "gone") != "back" {
		t.Errorf("a file over l1's whiteout: %v %q", err, read(t, o, "gone"))
	}
}

func TestRenames(t *testing.T) {
	m := layers(t)
	o := mount(t, m, true)
	if err := o.Rename("f1", "g"); err != nil {
		t.Fatal(err)
	}
	if read(t, o, "g") != "f1" || !strings.HasPrefix(read(t, o, "f1"), "error") {
		t.Errorf("after rename: g %q, f1 %q", read(t, o, "g"), read(t, o, "f1"))
	}
	if err := o.Rename("sub", "sub2"); !errors.Is(err, syscall.EXDEV) {
		t.Errorf("rename of a lower directory: %v", err)
	}
	if err := o.Rename("d", "d2"); !errors.Is(err, syscall.EXDEV) {
		t.Errorf("rename of a merged directory: %v", err)
	}
	if err := o.MkdirAs("n", as(0, 0o755)); err != nil {
		t.Fatal(err)
	}
	o.WriteFileAs("n/f", []byte("nf"), as(0, 0o644))
	if err := o.Rename("n", "m"); err != nil || read(t, o, "m/f") != "nf" {
		t.Errorf("rename of an upper directory: %v, %q", err, read(t, o, "m/f"))
	}
	if err := o.Rename("m", "o"); err != nil { // over an empty (opaque) directory
		t.Errorf("rename over an empty directory: %v", err)
	}
	if err := o.Rename("g", "a"); err != nil || read(t, o, "a") != "f1" {
		t.Errorf("rename over a lower file: %v, %q", err, read(t, o, "a"))
	}
}

func TestReadOnlyOverlay(t *testing.T) {
	m := layers(t)
	o := mount(t, m, false)
	if read(t, o, "a") != "a1" || list(t, o, "o") != "z" {
		t.Errorf("read-only overlay reads %q, o lists %q", read(t, o, "a"), list(t, o, "o"))
	}
	for _, err := range []error{o.WriteFileAs("a", nil, as(0, 0o644)), o.Remove("a"), o.MkdirAs("q", as(0, 0o755)), o.Chmod("a", 0)} {
		if !errors.Is(err, syscall.EROFS) {
			t.Errorf("a change: %v, want EROFS", err)
		}
	}
}

// BUG-0141: a file of the overlay reads at an offset, as glibc's loader
// maps its libraries and pread reads, from the lower layer and the upper.
func TestBug0141FilesReadAt(t *testing.T) {
	o := mount(t, layers(t), true)
	for _, name := range []string{"a", "f1", "d/x", "d/y"} {
		f, err := o.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		ra, isRA := f.(io.ReaderAt)
		if !isRA {
			t.Fatalf("%s: no ReadAt", name)
		}
		b := make([]byte, 1)
		if n, err := ra.ReadAt(b, 1); n != 1 || err != nil {
			t.Errorf("%s: ReadAt(1) = %d, %v", name, n, err)
		}
		f.Close()
	}
}
