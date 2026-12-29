package ntfs

// ntfs_test.go - the reader against testdata/small.ntfs.gz, a volume that
// Linux's drivers filled (tests/ntfs/make.py says with what) and whose
// files' SHA-256 those drivers gave (small.sums). Volumes Windows made are
// read by tests/regression/ntfs_interop.sh.

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"

	"burrow/kernel/fsattr"
	"burrow/kernel/vfs"
)

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// image is the fixture's bytes, the caller's to change.
func image(t testing.TB) []byte {
	t.Helper()
	z, err := os.Open("testdata/small.ntfs.gz")
	must(t, err)
	defer z.Close()
	r, err := gzip.NewReader(z)
	must(t, err)
	b, err := io.ReadAll(r)
	must(t, err)
	return b
}

func mount(t testing.TB, img []byte) *FS {
	t.Helper()
	f, err := Mount(bytes.NewReader(img))
	must(t, err)
	return f
}

// sums are the files the volume's makers saw, with their SHA-256.
func sums(t testing.TB) map[string]string {
	t.Helper()
	b, err := os.ReadFile("testdata/small.sums")
	must(t, err)
	out := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		sum, name, _ := strings.Cut(line, "  ")
		out[name] = sum
	}
	return out
}

// dataOf is a file's stream and its attributes.
func dataOf(t testing.TB, f *FS, name string) (*stream, *meta) {
	t.Helper()
	e, err := f.walk(name, true)
	must(t, err)
	m, err := f.meta(e.ref)
	must(t, err)
	s, err := f.stream(m.attrs, typeData, "")
	must(t, err)
	return s, m
}

func TestEveryFile(t *testing.T) {
	f := mount(t, image(t))
	want := sums(t)
	if f.Label != "SMALL" || f.Unclean() || len(want) < 60 {
		t.Errorf("label %q, unclean %v, %d files expected", f.Label, f.Unclean(), len(want))
	}
	links := map[string]string{"junction": "/C:/Users/Public", "wsl link": "dir/deeper",
		"link to a directory": "dir/deeper", "dir/link up": "../small.txt"}
	refused := 0
	must(t, fs.WalkDir(f, ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		if target, isLink := links[name]; isLink {
			got, err := f.ReadLink(name)
			if e.Type() != fs.ModeSymlink || got != target {
				t.Errorf("%s: a %v to %q, %v", name, e.Type(), got, err)
			}
			delete(links, name)
			return nil
		}
		b, err := fs.ReadFile(f, name)
		if errors.Is(err, syscall.EOPNOTSUPP) {
			refused++
			return nil
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(b)); err != nil || got != want[name] {
			t.Errorf("%s: %d bytes, %v, not what was written", name, len(b), err)
		}
		delete(want, name)
		return nil
	}))
	if len(want) != 0 || len(links) != 0 || refused != 1 {
		t.Errorf("not seen: files %v, links %v; %d refused", want, links, refused)
	}
}

// TestFixture: the volume has what the other tests claim to read.
func TestFixture(t *testing.T) {
	f := mount(t, image(t))
	list := func(m *meta) bool { return find(m.attrs, typeAttrList) != nil }
	if s, m := dataOf(t, f, "in pieces.txt"); len(s.extents) < 200 || !list(m) {
		t.Errorf("in pieces: %d pieces, a list %v", len(s.extents), list(m))
	}
	if s, _ := dataOf(t, f, "small.txt"); s.extents != nil {
		t.Error("small.txt is not in its record")
	}
	if s, _ := dataOf(t, f, "unwritten.bin"); s.written >= s.size {
		t.Errorf("unwritten.bin: %d of %d written", s.written, s.size)
	}
	s, _ := dataOf(t, f, "compressed/mixed.bin")
	if s.unit != 16 || s.stored(16) != 16 || s.stored(32) != 0 || s.stored(0) == 0 || s.stored(0) == 16 {
		t.Errorf("mixed.bin: units of %d: %d, %d, %d", s.unit, s.stored(0), s.stored(16), s.stored(32))
	}
	if e, err := f.walk("many", true); err != nil {
		t.Error(err)
	} else if m, _ := f.meta(e.ref); find(m.attrs, typeIndexAlloc) == nil {
		t.Error("the directory of many names has no blocks")
	}
}

// TestPieces reads anywhere and any length, and past the end.
func TestPieces(t *testing.T) {
	f := mount(t, image(t))
	r := rand.New(rand.NewSource(1))
	for _, name := range []string{"small.txt", "empty", "in pieces.txt", "sparse.bin", "unwritten.bin",
		"compressed/mixed.bin", "compressed/hole.bin", "compressed/text.txt"} {
		whole, err := fs.ReadFile(f, name)
		must(t, err)
		h, err := f.Open(name)
		must(t, err)
		for i := 0; i < 200; i++ {
			off := r.Int63n(int64(len(whole)) + 10)
			p := make([]byte, r.Intn(1<<r.Intn(18))+1)
			n, err := h.(io.ReaderAt).ReadAt(p, off)
			want := whole[min(off, int64(len(whole))):]
			want = want[:min(len(p), len(want))]
			if n != len(want) || !bytes.Equal(p[:n], want) || (err == io.EOF) != (n < len(p)) || err != nil && err != io.EOF {
				t.Fatalf("%s: %d bytes at %d: %d, %v", name, len(p), off, n, err)
			}
		}
	}
}

func TestNames(t *testing.T) {
	f := mount(t, image(t))
	for name, want := range map[string]string{
		"SMALL.TXT": "small\n", "übergrösse 日本 😀.txt": "", "ÜBERGRÖßE 日本 😀.TXT": "a name\n",
		"link to a directory/deepest/file": "down here\n", "dir/link up": "small\n", "DIR/Hard Link": "small\n",
	} {
		b, err := fs.ReadFile(f, name)
		if string(b) != want || (want == "") != errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %q, %v", name, b, err)
		}
	}
	for name, want := range map[string]error{"nothere": fs.ErrNotExist, "small.txt/x": syscall.ENOTDIR,
		"junction": fs.ErrNotExist, "$MFT": fs.ErrNotExist, "ALONGN~1.TXT": fs.ErrNotExist, "/dir": fs.ErrInvalid} {
		if _, err := f.Stat(name); !errors.Is(err, want) {
			t.Errorf("stat %s: %v, not %v", name, err, want)
		}
	}
	info, err := f.Stat("small.txt")
	must(t, err)
	a, _ := fsattr.Of(info)
	if a.Nlink != 2 || info.Mode() != 0o755 || info.ModTime().Year() < 2026 || a.Ino < firstUserRec {
		t.Errorf("small.txt: %+v, %v, %v", a, info.Mode(), info.ModTime())
	}
	if info, err = f.Stat("read only.txt"); err != nil || info.Mode() != 0o555 {
		t.Errorf("read only.txt: %v, %v", info, err)
	}
	if s := f.Space(); s.Total != 8<<20-4096 && s.Total != 8<<20 || s.Free == 0 || s.Free >= s.Total {
		t.Errorf("space: %+v", s)
	}
}

// TestFS is io/fs's own test. It opens all it lists, so what cannot be
// opened, links that lead nowhere and the refused file, is left out.
func TestFS(t *testing.T) {
	f := mount(t, image(t))
	sub, err := fs.Sub(f, "compressed")
	must(t, err)
	must(t, fstest.TestFS(sub, "text.txt", "mixed.bin"))
	if sub, err = fs.Sub(f, "dir/deeper"); err == nil {
		err = fstest.TestFS(sub, "deepest/file")
	}
	must(t, err)
}

// recordAt is where the file's record lies in the image; the table of so
// small a volume is in one run.
func recordAt(t testing.TB, f *FS, name string) int64 {
	t.Helper()
	e, err := f.walk(name, false)
	must(t, err)
	if len(f.mft.extents) != 1 {
		t.Fatal("the file table is in pieces")
	}
	return f.mft.extents[0].lcn*f.clusterBytes + int64(e.ref&refMask)*f.recordBytes
}

// attrAt is where a record's attribute of a kind lies in the image.
func attrAt(t testing.TB, img []byte, rec int64, kind uint32) int64 {
	t.Helper()
	at := rec + int64(le.Uint16(img[rec+frAttrs:]))
	for le.Uint32(img[at:]) != kind {
		if le.Uint32(img[at:]) == typeEnd {
			t.Fatalf("no attribute %#x", kind)
		}
		at += int64(le.Uint32(img[at+atLength:]))
	}
	return at
}

// TestRefused: what cannot be read says so, once for each reason.
func TestRefused(t *testing.T) {
	img := image(t)
	f := mount(t, img)
	at := attrAt(t, img, recordAt(t, f, "big.txt"), typeData)
	le.PutUint16(img[at+atFlags:], attrEncrypted)
	at = attrAt(t, img, recordAt(t, f, "sparse.bin"), typeStandardInfo)
	img[at+int64(le.Uint16(img[at+atValueOff:]))+0x22] |= faRecall >> 16
	f = mount(t, img)
	var said []string
	f.Warn = func(msg string) { said = append(said, msg) }
	for i := 0; i < 2; i++ {
		for name, want := range map[string]error{"big.txt": syscall.EACCES, "sparse.bin": syscall.EOPNOTSUPP, "program.exe": syscall.EOPNOTSUPP} {
			if _, err := f.Open(name); !errors.Is(err, want) {
				t.Errorf("%s: %v", name, err)
			}
			if _, err := f.Stat(name); err != nil {
				t.Errorf("stat %s: %v", name, err)
			}
		}
	}
	if len(said) != 3 {
		t.Errorf("said %q", said)
	}
	copy(img[bsOEM:], oemBitLocker)
	if _, err := Mount(bytes.NewReader(img)); err != ErrBitLocker || !Probe(bytes.NewReader(img)) {
		t.Errorf("a BitLocker volume: %v", err)
	}
	copy(img[bsOEM:], "MSDOS5.0")
	if _, err := Mount(bytes.NewReader(img)); err == nil || Probe(bytes.NewReader(img)) {
		t.Error("a FAT volume was taken for NTFS")
	}
}

// TestTornRecord: a record cut off in the middle of its write is an error.
func TestTornRecord(t *testing.T) {
	img := image(t)
	at := recordAt(t, mount(t, img), "small.txt")
	img[at+2*fixupStride-1]++
	f := mount(t, img)
	if _, err := f.Open("small.txt"); !errors.Is(err, syscall.EIO) {
		t.Errorf("a torn record: %v", err)
	}
	if _, err := fs.ReadFile(f, "big.txt"); err != nil {
		t.Errorf("the file beside it: %v", err)
	}
}

// TestNoWrites: through the VFS every change is EROFS.
func TestNoWrites(t *testing.T) {
	v := vfs.New()
	must(t, v.Mount("mnt", mount(t, image(t)), "ntfs"))
	for what, err := range map[string]error{
		"write":  v.WriteFile("mnt/small.txt", nil),
		"mkdir":  v.Mkdir("mnt/new"),
		"remove": v.Remove("mnt/small.txt"),
		"rename": v.Rename("mnt/small.txt", "mnt/other.txt"),
	} {
		if !errors.Is(err, syscall.EROFS) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func TestUnclean(t *testing.T) {
	img := image(t)
	f := mount(t, img)
	rec := f.mft.extents[0].lcn*f.clusterBytes + recVolume*f.recordBytes
	at := attrAt(t, img, rec, typeVolumeInfo)
	img[at+int64(le.Uint16(img[at+atValueOff:]))+0x0A] |= volumeDirty
	if !mount(t, img).Unclean() {
		t.Error("a volume marked dirty is said to be clean")
	}
}
