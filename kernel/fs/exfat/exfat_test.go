package exfat

// exfat_test.go - one thing at a time: reading (fstest), names, times,
// clusters, the space there is, removal under an open file. Damaged and
// foreign volumes are in damage_test.go, the random and the power-cut tests
// in random_test.go and powercut_test.go.

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"math/rand"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"burrow/kernel/fsattr"
)

func TestFS(t *testing.T) {
	const long = "docs/A name with spaces, é and 日本語 😀.text"
	f, d := volume(t, 8<<20, 4096)
	must(t, f.Mkdir("docs", 0, when))
	must(t, f.Mkdir("docs/deep", 0, when))
	must(t, f.WriteFile("hello.txt", []byte("hello\n"), 0, when))
	must(t, f.WriteFile("empty", nil, 0, when))
	must(t, f.WriteFile(long, bytes.Repeat([]byte("x"), 10000), 0, when))
	must(t, f.WriteFile("docs/deep/file", []byte("deep"), 0, when))
	mustVerify(t, d, "written")
	ro, err := Mount(bytes.NewReader(d.b))
	must(t, err)
	if ro.Label != "TESTDISK" {
		t.Errorf("label %q", ro.Label)
	}
	for _, fsys := range []fs.FS{f, ro} {
		if err := fstest.TestFS(fsys, "hello.txt", "empty", long, "docs/deep/file"); err != nil {
			t.Fatal(err)
		}
	}
	if err := ro.WriteFile("x", nil, 0, when); !errors.Is(err, syscall.EROFS) {
		t.Errorf("write on a read-only mount: %v", err)
	}
}

func TestNames(t *testing.T) {
	f, d := volume(t, 8<<20, 4096)
	must(t, f.WriteFile("Ünï.TXT", []byte("a"), 0, when))
	if got := mustRead(t, f, "üNÏ.txt"); string(got) != "a" {
		t.Errorf("another case reads %q", got)
	}
	if err := f.Mkdir("ünï.txt", 0, when); !errors.Is(err, fs.ErrExist) {
		t.Errorf("mkdir over another case: %v", err)
	}
	must(t, f.Rename("Ünï.TXT", "ünï.txt")) // a new case for the same file
	ents, err := fs.ReadDir(f, ".")
	if err != nil || len(ents) != 1 || ents[0].Name() != "ünï.txt" {
		t.Errorf("after a change of case: %v, %v", ents, err)
	}
	long := strings.Repeat("ß", 255)
	must(t, f.WriteFile(long, []byte("long"), 0, when))
	for name, want := range map[string]error{
		long + "x": syscall.ENAMETOOLONG, "a:b": syscall.EINVAL, "a\tb": syscall.EINVAL, "q?": syscall.EINVAL, `b\c`: syscall.EINVAL,
	} {
		if err := f.WriteFile(name, nil, 0, when); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", name, err, want)
		}
		if err := f.Rename("ünï.txt", name); !errors.Is(err, want) {
			t.Errorf("rename to %q: %v, want %v", name, err, want)
		}
	}
	mustVerify(t, d, "names")
}

func TestTimes(t *testing.T) {
	f, d := volume(t, 8<<20, 4096)
	m := time.Date(2031, 5, 6, 7, 8, 9, 870_000_000, time.UTC)
	must(t, f.WriteFile("a", nil, 0, m))
	must(t, f.Chtimes("a", when, time.Time{}))
	ro, err := Mount(bytes.NewReader(d.b))
	must(t, err)
	info, err := fs.Stat(ro, "a")
	must(t, err)
	a, _ := fsattr.Of(info)
	if !info.ModTime().Equal(m) || !a.Atime.Equal(when.Truncate(2*time.Second)) {
		t.Errorf("mtime %v, atime %v", info.ModTime(), a.Atime)
	}
	ts, tens := packTime(m)
	const east, west = 0x80 | 8, 0x80 | (0x80 - 20) // UTC+2 and UTC-5 in quarters of an hour
	if got := unpackTime(ts, tens, east); !got.Equal(m.Add(-2 * time.Hour)) {
		t.Errorf("UTC+2: %v", got)
	}
	if got := unpackTime(ts, tens, west); !got.Equal(m.Add(5 * time.Hour)) {
		t.Errorf("UTC-5: %v", got)
	}
}

// TestGrowsOutOfItsRun is PIT-228: two files growing in turns.
func TestGrowsOutOfItsRun(t *testing.T) {
	f, d := volume(t, 8<<20, 4096)
	r := rand.New(rand.NewSource(1))
	want := map[string][]byte{"a": nil, "b": nil}
	for _, n := range []string{"a", "b"} {
		must(t, f.WriteFile(n, nil, 0, when))
	}
	open := map[string]fsattr.BlockFile{"a": blocks(t, f, "a"), "b": blocks(t, f, "b")}
	for i := 0; i < 40; i++ {
		for _, n := range []string{"a", "b"} {
			p := make([]byte, 1+r.Intn(9000))
			r.Read(p)
			_, err := open[n].WriteAt(p, int64(len(want[n])))
			must(t, err)
			want[n] = append(want[n], p...)
		}
		if n, _ := f.lookup("a"); i == 0 && !n.contig {
			t.Error("a new file is not one run")
		}
	}
	if n, _ := f.lookup("a"); n.contig || len(n.runs) < 2 {
		t.Error("the file never left its run: the test tests nothing")
	}
	mustVerify(t, d, "grown")
	ro, err := Mount(bytes.NewReader(d.b))
	must(t, err)
	for n := range want {
		if !bytes.Equal(mustRead(t, ro, n), want[n]) {
			t.Errorf("%s differs", n)
		}
	}
}

func TestValidLength(t *testing.T) {
	f, d := volume(t, 8<<20, 4096)
	must(t, f.WriteFile("old", bytes.Repeat([]byte{0xAA}, 200<<10), 0, when))
	must(t, f.Remove("old")) // its clusters keep their bytes
	must(t, f.WriteFile("a", []byte("abc"), 0, when))
	b := blocks(t, f, "a")
	must(t, b.Truncate(100_000))
	want := append([]byte("abc"), make([]byte, 100_000-3)...)
	if !bytes.Equal(mustRead(t, f, "a"), want) {
		t.Error("a grown file does not read zeros")
	}
	_, err := b.WriteAt([]byte("tail"), 60_000)
	must(t, err)
	copy(want[60_000:], "tail")
	must(t, b.Truncate(60_002))
	must(t, b.Truncate(100_000))
	want = append(want[:60_002], make([]byte, 100_000-60_002)...)
	ro, err := Mount(bytes.NewReader(d.b))
	must(t, err)
	if !bytes.Equal(mustRead(t, f, "a"), want) || !bytes.Equal(mustRead(t, ro, "a"), want) {
		t.Error("after a write past the valid length")
	}
	mustVerify(t, d, "valid length")
}

func TestFullVolume(t *testing.T) {
	f, d := volume(t, 1<<20, 4096)
	must(t, f.WriteFile("a", nil, 0, when))
	b := blocks(t, f, "a")
	free := int64(f.free) * f.clusterBytes
	n, err := b.WriteAt(make([]byte, free+5000), 0)
	if int64(n) != free || !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("wrote %d of %d free, %v", n, free, err)
	}
	if err := f.WriteFile("b", []byte("x"), 0, when); !errors.Is(err, syscall.ENOSPC) {
		t.Errorf("a file on a full volume: %v", err)
	}
	must(t, f.WriteFile("b", nil, 0, when))
	if err := b.Truncate(free + 1); !errors.Is(err, syscall.ENOSPC) {
		t.Errorf("grown on a full volume: %v", err)
	}
	must(t, f.WriteFile("a", bytes.Repeat([]byte("n"), int(free)), 0, when)) // over the old
	mustVerify(t, d, "full")
	must(t, b.Truncate(0))
	if got := int64(f.free) * f.clusterBytes; got != free {
		t.Errorf("%d bytes free after, %d before", got, free)
	}
	mustVerify(t, d, "emptied")
}

func TestRemovedWhileOpen(t *testing.T) {
	f, d := volume(t, 8<<20, 4096)
	aas, bbs := bytes.Repeat([]byte("a"), 9000), bytes.Repeat([]byte("b"), 9000)
	must(t, f.WriteFile("a", aas, 0, when))
	must(t, f.WriteFile("b", bbs, 0, when))
	free := f.free
	h, err := f.Open("a")
	must(t, err)
	b, err := f.OpenBlocks("b")
	must(t, err)
	must(t, f.Rename("a", "c"))
	must(t, f.Rename("b", "c")) // the first file loses its last name
	must(t, f.Remove("c"))      // and so does the second
	must(t, f.WriteFile("new", bytes.Repeat([]byte("n"), 30000), 0, when))
	if got, err := io.ReadAll(h); err != nil || !bytes.Equal(got, aas) {
		t.Errorf("a removed file read through its handle: %d bytes, %v", len(got), err)
	}
	_, err = b.WriteAt([]byte("still here"), 20000)
	must(t, err)
	got := make([]byte, 9000)
	if _, err := b.ReadAt(got, 0); err != nil || !bytes.Equal(got, bbs) {
		t.Errorf("a removed file changed in place: %v", err)
	}
	must(t, h.Close())
	h.Close() // a second close is none
	must(t, b.(io.Closer).Close())
	must(t, f.Remove("new"))
	if f.free != free+6 {
		t.Errorf("%d clusters free, want %d", f.free, free+6)
	}
	mustVerify(t, d, "removed while open")
}

func TestRenameRules(t *testing.T) {
	f, d := volume(t, 8<<20, 4096)
	for _, n := range []string{"d", "d/e", "full", "empty"} {
		must(t, f.Mkdir(n, 0, when))
	}
	must(t, f.WriteFile("full/x", []byte("x"), 0, when))
	must(t, f.WriteFile("file", []byte("f"), 0, when))
	for _, c := range []struct {
		from, to string
		want     error
	}{{"d", "d/e/f", syscall.EINVAL}, {"d", "full", syscall.ENOTEMPTY}, {"d", "file", syscall.ENOTDIR},
		{"file", "empty", syscall.EISDIR}, {"none", "x", fs.ErrNotExist}, {"file", "none/x", fs.ErrNotExist}} {
		if err := f.Rename(c.from, c.to); !errors.Is(err, c.want) {
			t.Errorf("rename %s %s: %v, want %v", c.from, c.to, err, c.want)
		}
	}
	const moved = "empty/e/a much longer name than it had before"
	must(t, f.Rename("d", "empty"))
	must(t, f.Rename("file", moved))
	if got := mustRead(t, f, moved); string(got) != "f" {
		t.Errorf("moved file: %q", got)
	}
	mustVerify(t, d, "renames")
}

// TestDirtyFlag: set while something is unsynced, and never cleared on a
// volume that came with it.
func TestDirtyFlag(t *testing.T) {
	f, d := volume(t, 8<<20, 4096)
	dirty := func(d *memDisk) bool { return le.Uint16(d.b[bsVolumeFlags:])&flagDirty != 0 }
	must(t, f.Sync())
	if dirty(d) {
		t.Error("dirty with nothing written")
	}
	must(t, f.WriteFile("a", nil, 0, when))
	if !dirty(d) {
		t.Error("clean with something unsynced")
	}
	cut := &memDisk{b: append([]byte(nil), d.b...)}
	must(t, f.Sync())
	if dirty(d) {
		t.Error("dirty after a sync")
	}
	g, err := MountRW(cut)
	must(t, err)
	if !g.Unclean() {
		t.Error("a dirty volume mounts as clean")
	}
	must(t, g.WriteFile("b", nil, 0, when))
	must(t, g.Sync())
	if !dirty(cut) {
		t.Error("a volume found dirty was called clean")
	}
}

// TestEvict: directories with nothing open below them leave memory, and an
// open file stays the file it was.
func TestEvict(t *testing.T) {
	f, d := volume(t, 32<<20, 4096)
	must(t, f.Mkdir("held", 0, when))
	must(t, f.WriteFile("held/a", []byte("one"), 0, when))
	b := blocks(t, f, "held/a")
	for i := 0; i < 20; i++ {
		dir := strings.Repeat("d", i+1)
		must(t, f.Mkdir(dir, 0, when))
		must(t, f.WriteFile(dir+"/f", []byte(dir), 0, when))
	}
	if f.evict(f.root) {
		t.Error("everything was let go, with a file open")
	}
	if n, _ := f.lookup("held"); n.dir == nil {
		t.Error("an open file's directory was let go")
	}
	if n, _ := f.lookup("d"); n.dir != nil {
		t.Error("an unused directory was kept")
	}
	_, err := b.WriteAt([]byte("two"), 0)
	must(t, err)
	if string(mustRead(t, f, "held/a")) != "two" || string(mustRead(t, f, "ddd/f")) != "ddd" {
		t.Error("read back something else")
	}
	mustVerify(t, d, "evicted")
}

// TestPast4GiB: a file bigger than FAT32 can hold, on a disk that keeps
// only what is not zero.
func TestPast4GiB(t *testing.T) {
	const size = 8 << 30
	d := &sparseDisk{pages: map[int64][]byte{}}
	must(t, Format(d, size, Options{}))
	f, err := MountRW(d)
	must(t, err)
	must(t, f.WriteFile("film", []byte("start"), 0, when))
	b := blocks(t, f, "film")
	const at = 5<<30 + 12345
	_, err = b.WriteAt([]byte("the end"), at)
	must(t, err)
	must(t, f.Sync())
	ro, err := Mount(d)
	must(t, err)
	h, err := ro.Open("film")
	must(t, err)
	got := make([]byte, 20)
	n, err := h.(io.ReaderAt).ReadAt(got, at-5)
	if info, _ := h.Stat(); info.Size() != at+7 || n != 12 || err != io.EOF || string(got[:n]) != "\x00\x00\x00\x00\x00the end" {
		t.Errorf("%d bytes long; %q, %v at its end", info.Size(), got[:n], err)
	}
}

type sparseDisk struct{ pages map[int64][]byte }

const sparsePage = 64 << 10

func (d *sparseDisk) each(n int, off int64, do func(page int64, in, from, n int)) {
	for done := 0; done < n; {
		at := off + int64(done)
		in := int(at % sparsePage)
		k := min(n-done, sparsePage-in)
		do(at/sparsePage, in, done, k)
		done += k
	}
}

func (d *sparseDisk) ReadAt(p []byte, off int64) (int, error) {
	clear(p)
	d.each(len(p), off, func(page int64, in, from, n int) {
		if b := d.pages[page]; b != nil {
			copy(p[from:from+n], b[in:])
		}
	})
	return len(p), nil
}

var zeroPage = make([]byte, sparsePage)

func (d *sparseDisk) WriteAt(p []byte, off int64) (int, error) {
	d.each(len(p), off, func(page int64, in, from, n int) {
		b := d.pages[page]
		if b == nil && bytes.Equal(p[from:from+n], zeroPage[:n]) {
			return
		}
		if b == nil {
			b = make([]byte, sparsePage)
			d.pages[page] = b
		}
		copy(b[in:], p[from:from+n])
	})
	return len(p), nil
}

func (d *sparseDisk) Flush() error { return nil }
