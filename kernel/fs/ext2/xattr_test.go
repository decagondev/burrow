package ext2_test

// xattr_test.go - extended attributes (W41-S02): random operations on ext2
// and memfs side by side, on 128-byte inodes (every attribute in a block)
// and 256-byte ones (in the inode while they fit), the attributes compared
// and e2fsck clean after each run and a remount; debugfs reads what ext2
// wrote and ext2 reads what debugfs wrote; a block two inodes share is
// copied, never changed, and freed with its last holder; the errors.

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"burrow/kernel/fs/ext2"
	"burrow/kernel/fs/memfs"
	"burrow/kernel/fsattr"
)

type xattrFS interface {
	writer
	fsattr.Xattrer
}

var xattrNames = []string{"user.a", "user.bb", "user.mime_type", "trusted.overlay.opaque", "security.selinux"}

// xattrStep is one random attribute operation, or a file one.
func xattrStep(r *rand.Rand, e, m xattrFS) (string, error, error) {
	file := []string{"f1", "f2", "d"}[r.Intn(3)]
	attr := xattrNames[r.Intn(len(xattrNames))]
	switch r.Intn(10) {
	case 0, 1, 2, 3:
		v := bytes.Repeat([]byte{byte('a' + r.Intn(26))}, []int{0, 1, 5, 40, 90, 200}[r.Intn(6)])
		how := []int{0, 0, fsattr.XattrCreate, fsattr.XattrReplace}[r.Intn(4)]
		return fmt.Sprintf("set %s %s %d %d", file, attr, len(v), how), e.SetXattr(file, attr, v, how), m.SetXattr(file, attr, v, how)
	case 4, 5:
		return fmt.Sprintf("remove %s %s", file, attr), e.RemoveXattr(file, attr), m.RemoveXattr(file, attr)
	case 6:
		f := []string{"f1", "f2"}[r.Intn(2)]
		return "remove " + f, e.Remove(f), m.Remove(f)
	case 7:
		f := []string{"f1", "f2"}[r.Intn(2)]
		d := bytes.Repeat([]byte("z"), r.Intn(3000))
		return "write " + f, e.WriteFile(f, d, 0o644, when), m.WriteFile(f, d, 0o644, when)
	case 8:
		return "rename f1 f2", e.Rename("f1", "f2"), m.Rename("f1", "f2")
	}
	return "get " + file, nil, nil
}

// xattrListing is every name's attributes, as name=value lines.
func xattrListing(t *testing.T, x fsattr.Xattrer) string {
	t.Helper()
	var out []string
	for _, f := range []string{"f1", "f2", "d"} {
		names, err := x.Xattrs(f)
		if err != nil {
			out = append(out, f+": "+errName(err))
			continue
		}
		sort.Strings(names) // ext2 lists them in its own order
		for _, n := range names {
			v, err := x.Xattr(f, n)
			if err != nil {
				t.Fatalf("%s: listed %s, but %v", f, n, err)
			}
			out = append(out, fmt.Sprintf("%s %s=%q", f, n, v))
		}
	}
	return strings.Join(out, "\n")
}

func errName(err error) string {
	if errors.Is(err, os.ErrNotExist) {
		return "missing"
	}
	return err.Error()
}

func TestXattrsRandomAgainstMemfs(t *testing.T) {
	tool(t, "mke2fs")
	for _, isize := range []string{"128", "256"} {
		for seed := int64(1); seed <= 8; seed++ {
			img := blank(t, "-I", isize)
			e, done := mountRW(t, img)
			m := memfs.New()
			for _, x := range []xattrFS{e, m} {
				x.WriteFile("f1", []byte("one"), 0o644, when)
				x.WriteFile("f2", []byte("two"), 0o644, when)
				x.Mkdir("d", 0o755, when)
			}
			r := rand.New(rand.NewSource(seed))
			var log []string
			for i := 0; i < 120; i++ {
				what, ee, me := xattrStep(r, e, m)
				log = append(log, what)
				if (ee == nil) != (me == nil) || ee != nil && !sameErrno(ee, me) {
					t.Fatalf("-I %s seed %d step %d (%s): ext2 %v, memfs %v\n%s", isize, seed, i, what, ee, me, strings.Join(log, "\n"))
				}
			}
			want := xattrListing(t, m)
			if got := xattrListing(t, e); got != want {
				t.Fatalf("-I %s seed %d: ext2\n%s\nmemfs\n%s\nafter\n%s", isize, seed, got, want, strings.Join(log, "\n"))
			}
			done()
			fsck(t, img, fmt.Sprintf("-I %s seed %d", isize, seed))
			e2, done2 := mountRW(t, img)
			if got := xattrListing(t, e2); got != want {
				t.Fatalf("-I %s seed %d after remounting:\n%s\nwant\n%s", isize, seed, got, want)
			}
			done2()
		}
	}
}

func sameErrno(a, b error) bool {
	for _, n := range []syscall.Errno{syscall.ENODATA, syscall.EEXIST, syscall.ENOENT} {
		if errors.Is(a, n) != errors.Is(b, n) {
			return false
		}
	}
	return true
}

func TestXattrsDebugfsReadsWhatExt2Wrote(t *testing.T) {
	img := blank(t, "-I", "256")
	e, done := mountRW(t, img)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(e.WriteFile("small", []byte("s"), 0o644, when))
	must(e.WriteFile("big", []byte("b"), 0o644, when))
	must(e.SetXattr("small", "user.note", []byte("in the inode"), 0))
	must(e.SetXattr("big", "user.note", []byte("in a block"), 0))
	must(e.SetXattr("big", "user.pad", bytes.Repeat([]byte("p"), 300), 0))
	must(e.SetXattr("big", "trusted.overlay.opaque", []byte("y"), 0))
	done()
	fsck(t, img, "after setting attributes")
	dbg := tool(t, "debugfs")
	for f, wants := range map[string][]string{
		"small": {`user.note (12) = "in the inode"`},
		"big":   {`user.note (10) = "in a block"`, "user.pad (300)", `trusted.overlay.opaque (1) = "y"`},
	} {
		out := run(t, dbg, "-R", "ea_list /"+f, img)
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("debugfs ea_list /%s lacks %q:\n%s", f, w, out)
			}
		}
	}
	if s := run(t, dbg, "-R", "stat /big", img); !regexp.MustCompile(`File ACL: [1-9]`).MatchString(s) {
		t.Errorf("big has no attribute block:\n%s", s)
	}
	if s := run(t, dbg, "-R", "stat /small", img); !strings.Contains(s, "File ACL: 0") {
		t.Errorf("small's attribute is not in its inode:\n%s", s)
	}
}

func TestXattrsExt2ReadsWhatDebugfsWrote(t *testing.T) {
	img := blank(t, "-I", "256")
	dbg := tool(t, "debugfs")
	run(t, dbg, "-w", "-R", "write /dev/null /file", img)
	run(t, dbg, "-w", "-R", "ea_set /file user.from debugfs", img)
	run(t, dbg, "-w", "-R", "ea_set /file user.long "+strings.Repeat("L", 400), img)
	fsck(t, img, "after debugfs")
	e, done := mountRW(t, img)
	defer done()
	if v, err := e.Xattr("file", "user.from"); err != nil || string(v) != "debugfs" {
		t.Errorf("user.from = %q, %v", v, err)
	}
	if v, err := e.Xattr("file", "user.long"); err != nil || len(v) != 400 {
		t.Errorf("user.long = %d bytes, %v", len(v), err)
	}
	if n, err := e.Xattrs("file"); err != nil || strings.Join(n, " ") != "user.from user.long" {
		t.Errorf("Xattrs = %q, %v", n, err)
	}
}

// fileACL is ino's attribute block and block count, by debugfs.
func fileACL(t *testing.T, img, name string) (blk, count int) {
	t.Helper()
	s := run(t, tool(t, "debugfs"), "-R", "stat "+name, img)
	a := regexp.MustCompile(`File ACL: (\d+)`).FindStringSubmatch(s)
	c := regexp.MustCompile(`Blockcount: (\d+)`).FindStringSubmatch(s)
	if a == nil || c == nil {
		t.Fatalf("debugfs stat %s:\n%s", name, s)
	}
	blk, _ = strconv.Atoi(a[1])
	count, _ = strconv.Atoi(c[1])
	return blk, count
}

func TestXattrsSharedBlockIsCopied(t *testing.T) {
	img := blank(t, "-I", "128") // attributes in blocks
	e, done := mountRW(t, img)
	e.WriteFile("a", []byte("a"), 0o644, when)
	e.WriteFile("b", []byte("b"), 0o644, when)
	if err := e.SetXattr("a", "user.shared", []byte("same"), 0); err != nil {
		t.Fatal(err)
	}
	done()
	blk, _ := fileACL(t, img, "/a")
	_, bCount := fileACL(t, img, "/b")
	dbg := tool(t, "debugfs") // b shares a's block, as Linux's ext2 shares equal ones
	run(t, dbg, "-w", "-R", fmt.Sprintf("sif /b file_acl %d", blk), img)
	run(t, dbg, "-w", "-R", fmt.Sprintf("sif /b blocks %d", bCount+2), img)
	f, err := os.OpenFile(img, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteAt([]byte{2, 0, 0, 0}, int64(blk)*1024+4) // h_refcount
	f.Close()
	fsck(t, img, "with a shared block")

	e, done = mountRW(t, img)
	if v, err := e.Xattr("b", "user.shared"); err != nil || string(v) != "same" {
		t.Fatalf("b reads the shared block: %q, %v", v, err)
	}
	if err := e.SetXattr("b", "user.shared", []byte("mine"), 0); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.Xattr("a", "user.shared"); string(v) != "same" {
		t.Errorf("a's value changed with b's: %q", v)
	}
	done()
	fsck(t, img, "after b's change")
	if nb, _ := fileACL(t, img, "/b"); nb == blk || nb == 0 {
		t.Errorf("b's block is %d, a's %d: want a copy", nb, blk)
	}
	e, done = mountRW(t, img)
	if err := e.Remove("a"); err != nil {
		t.Fatal(err)
	}
	if err := e.RemoveXattr("b", "user.shared"); err != nil {
		t.Fatal(err)
	}
	done()
	fsck(t, img, "after a's removal and b's last attribute")
	if nb, c := fileACL(t, img, "/b"); nb != 0 || c != bCount {
		t.Errorf("b keeps block %d, count %d (want 0, %d)", nb, c, bCount)
	}
}

func TestXattrErrors(t *testing.T) {
	img := blank(t)
	e, done := mountRW(t, img)
	defer done()
	e.WriteFile("f", []byte("f"), 0o644, when)
	for _, c := range []struct {
		what string
		err  error
		want syscall.Errno
	}{
		{"get a missing one", func() error { _, err := e.Xattr("f", "user.none"); return err }(), syscall.ENODATA},
		{"remove a missing one", e.RemoveXattr("f", "user.none"), syscall.ENODATA},
		{"replace a missing one", e.SetXattr("f", "user.x", []byte("1"), fsattr.XattrReplace), syscall.ENODATA},
		{"an unknown namespace", e.SetXattr("f", "other.x", []byte("1"), 0), syscall.EOPNOTSUPP},
		{"a bare prefix", e.SetXattr("f", "user.", []byte("1"), 0), syscall.EOPNOTSUPP},
		{"a value bigger than a block", e.SetXattr("f", "user.x", make([]byte, 1024), 0), syscall.ERANGE},
	} {
		if !errors.Is(c.err, c.want) {
			t.Errorf("%s: %v, want %v", c.what, c.err, c.want)
		}
	}
	if err := e.SetXattr("f", "user.x", []byte("1"), fsattr.XattrCreate); err != nil {
		t.Fatal(err)
	}
	if err := e.SetXattr("f", "user.x", []byte("2"), fsattr.XattrCreate); !errors.Is(err, syscall.EEXIST) {
		t.Errorf("create over one: %v", err)
	}
	for i := 0; ; i++ { // a full block
		err := e.SetXattr("f", fmt.Sprintf("user.fill%d", i), make([]byte, 100), 0)
		if errors.Is(err, syscall.ENOSPC) {
			break
		}
		if err != nil || i > 20 {
			t.Fatalf("filling the block: %d, %v", i, err)
		}
	}
	e.SetFlags("f", immutableFL)
	if err := e.SetXattr("f", "user.y", nil, 0); !errors.Is(err, syscall.EPERM) {
		t.Errorf("set on an immutable file: %v", err)
	}
	if err := e.RemoveXattr("f", "user.x"); !errors.Is(err, syscall.EPERM) {
		t.Errorf("remove on an immutable file: %v", err)
	}
	e.SetFlags("f", 0)
	if err := e.Sync(); err != nil { // W47-S02: a second mount reads the disk
		t.Fatal(err)
	}
	ro, _ := mount(t, img)
	if v, err := ro.Xattr("f", "user.x"); err != nil || string(v) != "1" {
		t.Errorf("read-only mount: %q, %v", v, err)
	}
	if err := ro.SetXattr("f", "user.z", nil, 0); err == nil {
		t.Error("a read-only mount took a change")
	}
}

var _ fsattr.Xattrer = (*ext2.FS)(nil)
