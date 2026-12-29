package ext2_test

// ext4_test.go - the reader on ext3's and ext4's volumes (W57-S01), all of
// them made by mke2fs and debugfs: ext2's own checks on every variant, a
// tree of extents several levels deep, blocks set aside and not written,
// sums that do not match, and volumes damaged at random, which may fail but
// never panic, hang or eat the memory. Docs: WAVE-57-ext4.md (S01).

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"burrow/kernel/fs/ext2"
)

// ext4Variants are what ext4 volumes of different ages and options look like.
var ext4Variants = []struct {
	name, kind string
	opts       []string
}{
	{"ext3", "ext3", []string{"-t", "ext3", "-b", "1024"}},
	{"ext4 1KiB", "ext4", []string{"-t", "ext4", "-b", "1024", "-O", "metadata_csum,64bit"}},
	{"ext4 2KiB", "ext4", []string{"-t", "ext4", "-b", "2048", "-O", "metadata_csum,64bit"}},
	{"ext4 4KiB", "ext4", []string{"-t", "ext4", "-b", "4096", "-O", "metadata_csum,64bit"}},
	{"a seed of its own", "ext4", []string{"-t", "ext4", "-b", "1024", "-O", "metadata_csum,metadata_csum_seed,orphan_file"}},
	{"crc16 descriptors", "ext4", []string{"-t", "ext4", "-b", "1024", "-O", "^metadata_csum,uninit_bg,^64bit"}},
	{"crc16 64-bit", "ext4", []string{"-t", "ext4", "-b", "1024", "-O", "^metadata_csum,uninit_bg,64bit"}},
	{"meta_bg", "ext4", []string{"-t", "ext4", "-b", "1024", "-g", "256", "-O", "metadata_csum,64bit,meta_bg,^resize_inode"}},
	{"sparse_super2", "ext4", []string{"-t", "ext4", "-b", "1024", "-g", "256", "-O", "meta_bg,^resize_inode,sparse_super2"}},
	{"small inodes", "ext4", []string{"-t", "ext4", "-b", "1024", "-I", "128", "-O", "metadata_csum"}},
}

func TestExt4Volumes(t *testing.T) {
	src := tree(t)
	for _, tc := range ext4Variants {
		t.Run(tc.name, func(t *testing.T) {
			fsys, _ := mount(t, image(t, src, tc.opts...))
			if fsys.Kind() != tc.kind || fsys.ReadOnlyFeatures != (tc.kind == "ext4") {
				t.Errorf("kind %s, read-only features %v", fsys.Kind(), fsys.ReadOnlyFeatures)
			}
			full := tc.name == "ext4 1KiB" || tc.name == "ext4 4KiB" // it reads each file byte by byte
			if err := error(nil); full {
				err = fstest.TestFS(fsys, "hello.txt", "d/hard.txt", "d/sub/deep.txt", "big.bin", "sparse", "long/"+name(longFiles))
				if err != nil {
					t.Fatal(err)
				}
			}
			checkContents(t, fsys)
			checkLinks(t, fsys)
			checkAttrs(t, fsys)
			if ents, err := fs.ReadDir(fsys, "long"); err != nil || len(ents) != longFiles {
				t.Errorf("long: %d entries, %v", len(ents), err)
			}
		})
	}
}

// pieces makes a file of n written blocks with a hole after each.
func pieces(t *testing.T, path string, n, block int) []byte {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want := make([]byte, (2*n-1)*block)
	for i := range n {
		b := bytes.Repeat([]byte{byte(1 + i%255)}, block)
		copy(want[2*i*block:], b)
		if _, err := f.WriteAt(b, int64(2*i*block)); err != nil {
			t.Fatal(err)
		}
	}
	return want
}

func TestDeepExtentTree(t *testing.T) {
	src := t.TempDir()
	want := pieces(t, filepath.Join(src, "pieces"), 3000, 4096)
	img := image(t, src, "-t", "ext4", "-b", "1024", "-O", "metadata_csum")
	if out := run(t, tool(t, "debugfs"), "-R", "dump_extents /pieces", img); !strings.Contains(out, " 2/ 2 ") {
		t.Fatalf("the tree is not three levels deep:\n%.600s", out)
	}
	fsys, _ := mount(t, img)
	got, err := fs.ReadFile(fsys, "pieces")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%d bytes, %v; want %d", len(got), err, len(want))
	}
	f, _ := fsys.Open("pieces")
	defer f.Close()
	r := rand.New(rand.NewSource(1))
	for range 300 { // from the middle of a run or a hole
		off := r.Intn(len(want))
		b := make([]byte, 1+r.Intn(9000))
		n, err := f.(io.ReaderAt).ReadAt(b, int64(off))
		if err != nil && err != io.EOF || !bytes.Equal(b[:n], want[off:min(len(want), off+len(b))]) {
			t.Fatalf("%d bytes at %d: %d, %v", len(b), off, n, err)
		}
	}
}

// TestUnwrittenExtent: blocks fallocate set aside hold old data on the disk
// and read as zeros.
func TestUnwrittenExtent(t *testing.T) {
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "f"), []byte("start"), 0o644)
	img := image(t, src, "-t", "ext4", "-b", "1024")
	debugfs := tool(t, "debugfs")
	run(t, debugfs, "-w", "-R", "fallocate /f 1 20", img)
	run(t, debugfs, "-w", "-R", "sif /f size 20480", img)
	out := run(t, debugfs, "-R", "blocks /f", img)
	blks := strings.Fields(out[strings.LastIndex(strings.TrimSpace(out), "\n")+1:])
	b, err := os.ReadFile(img)
	if err != nil || len(blks) < 20 {
		t.Fatalf("blocks %q, %v", out, err)
	}
	for _, s := range blks[1:] {
		n, _ := strconv.Atoi(s)
		copy(b[n*1024:], "old data of a deleted file")
	}
	fsys, err := ext2.Mount(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	got, err := fs.ReadFile(fsys, "f")
	if err != nil || !bytes.Equal(got, append([]byte("start"), make([]byte, 20480-5)...)) {
		t.Errorf("%d bytes, %v: %.60q", len(got), err, bytes.Trim(got, "\x00"))
	}
}

// blockOf is the disk's block number debugfs's answer to cmd names with re.
func blockOf(t *testing.T, img, cmd, re string) int {
	t.Helper()
	out := run(t, tool(t, "debugfs"), "-R", cmd, img)
	m := regexp.MustCompile(re).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("%s: no %s in\n%s", cmd, re, out)
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// TestWrongChecksums: one flipped bit in each kind of metadata is found.
func TestWrongChecksums(t *testing.T) {
	src := tree(t)
	pieces(t, filepath.Join(src, "pieces"), 400, 1024)
	img := image(t, src, "-t", "ext4", "-b", "1024", "-O", "metadata_csum,64bit")
	run(t, tool(t, "debugfs"), "-w", "-R", "ea_set /hello.txt user.big "+strings.Repeat("v", 300), img)
	good, err := os.ReadFile(img)
	if err != nil {
		t.Fatal(err)
	}
	imap := run(t, tool(t, "debugfs"), "-R", "imap /empty", img)
	m := regexp.MustCompile(`block (\d+), offset (0x[0-9a-f]+)`).FindStringSubmatch(imap)
	if m == nil {
		t.Fatalf("imap: %s", imap)
	}
	blk, _ := strconv.Atoi(m[1])
	in, _ := strconv.ParseInt(m[2], 0, 64)
	read := func(p string) func(*ext2.FS) error {
		return func(f *ext2.FS) error { _, err := fs.ReadFile(f, p); return err }
	}
	for _, tc := range []struct {
		what string
		at   int
		do   func(*ext2.FS) error // nil: the mount itself fails
	}{
		{"superblock", 1024 + 48, nil},
		{"descriptor", 2048 + 12, nil},
		{"inode", blk*1024 + int(in) + 8, read("empty")},
		{"directory", blockOf(t, img, "blocks /d/sub", `(?m)^(\d+)`)*1024 + 30, read("d/sub/deep.txt")},
		{"extent node", blockOf(t, img, "ex /pieces", `(?m)^ 0/ .*?- *\d+ +(\d+)`)*1024 + 900, read("pieces")},
		{"attributes", blockOf(t, img, "stat /hello.txt", `File ACL: (\d+)`)*1024 + 1000, func(f *ext2.FS) error {
			_, err := f.Xattr("hello.txt", "user.big")
			return err
		}},
	} {
		b := bytes.Clone(good)
		b[tc.at] ^= 0x10
		f, err := ext2.Mount(bytes.NewReader(b))
		if err == nil && tc.do != nil {
			err = tc.do(f)
		}
		if err == nil || !strings.Contains(err.Error(), "wrong checksum") {
			t.Errorf("a flipped bit in the %s: %v", tc.what, err)
		}
	}
}

// readVolume opens, reads and lists all it can reach, and counts the files.
func readVolume(f *ext2.FS) (files int) {
	entries, total := 0, int64(0)
	fs.WalkDir(f, ".", func(p string, d fs.DirEntry, err error) error {
		if entries++; entries > 5000 || total > 200<<20 {
			return fs.SkipAll // damage can make a directory its own child
		}
		if strings.Count(p, "/") > 40 {
			return fs.SkipDir
		}
		if err != nil || d.IsDir() {
			return nil
		}
		f.Xattrs(p)
		f.ReadLink(p)
		if in, err := f.Open(p); err == nil {
			n, err := io.Copy(io.Discard, io.LimitReader(in, 80<<20))
			total += n
			if err == nil {
				files++
			}
			in.Close()
		}
		return nil
	})
	return files
}

func TestDamagedVolumes(t *testing.T) {
	src := t.TempDir()
	for i := range 60 {
		os.WriteFile(filepath.Join(src, name(i)), bytes.Repeat([]byte("x"), i*100), 0o644)
	}
	os.MkdirAll(filepath.Join(src, "a/b/c"), 0o755)
	os.Symlink(slowTarget, filepath.Join(src, "a/slow"))
	pieces(t, filepath.Join(src, "a/pieces"), 500, 1024)
	mounted, files := 0, 0
	for _, opts := range [][]string{ // without sums: they would hide the damage from the code below them
		{"-t", "ext4", "-b", "1024", "-O", "^metadata_csum,^uninit_bg,64bit"},
		{"-t", "ext2", "-b", "1024"},
	} {
		img := image(t, src, opts...)
		good, err := os.ReadFile(img)
		if err != nil {
			t.Fatal(err)
		}
		itable := blockOf(t, img, "stats", `inode table at (\d+)`) * 1024
		targets := []int{itable + 10*256, itable + 20*256,
			blockOf(t, img, "blocks /", `(?m)^(\d+)`) * 1024, blockOf(t, img, "blocks /a", `(?m)^(\d+)`) * 1024}
		if opts[1] == "ext4" {
			targets = append(targets, blockOf(t, img, "ex /a/pieces", `(?m)^ 0/ .*?- *\d+ +(\d+)`)*1024)
		}
		for seed := int64(0); seed < 300; seed++ {
			r := rand.New(rand.NewSource(seed))
			bad := bytes.Clone(good)
			for range 1 + r.Intn(20) {
				value := byte(r.Int())
				if r.Intn(3) == 0 {
					value = []byte{0, 1, 0x7F, 0x80, 0xFF}[r.Intn(5)]
				}
				switch at := targets[r.Intn(len(targets))]; r.Intn(20) {
				case 0:
					bad[1024+r.Intn(400)] = value
				case 1:
					bad[2048+r.Intn(128)] = value
				case 2, 3:
					bad[itable+256+r.Intn(256)] = value // the root's inode
				default:
					bad[at+r.Intn(1024)] = value
				}
			}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			if f, err := ext2.Mount(bytes.NewReader(bad)); err == nil {
				mounted++
				files += readVolume(f)
			}
			runtime.ReadMemStats(&after)
			if d := time.Since(start); d > 20*time.Second {
				t.Errorf("%v seed %d took %v", opts, seed, d)
			}
			if n := after.TotalAlloc - before.TotalAlloc; n > 1<<30 {
				t.Errorf("%v seed %d allocated %d MiB", opts, seed, n>>20)
			}
		}
	}
	if mounted < 200 || files < 5000 {
		t.Errorf("%d of 600 volumes mounted, %d files read: too great a damage to test anything", mounted, files)
	}
	t.Log(fmt.Sprintf("%d of 600 damaged volumes mounted, %d files read", mounted, files))
}
