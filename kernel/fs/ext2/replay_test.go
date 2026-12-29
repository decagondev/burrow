package ext2_test

// replay_test.go - volumes with a journal to replay (W57-S02): debugfs
// writes the transactions, and e2fsck, which replays them its own way, says
// what the volume must hold after. Volumes Linux's driver left are in
// tests/regression/ext4_interop.sh. Docs: WAVE-57-ext4.md (S02).

import (
	"bytes"
	"crypto/sha256"
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"burrow/kernel/fs/ext2"
)

var journals = []struct {
	name, open string
	block      int
	opts       []string
}{
	{"ext3", "jo", 1024, []string{"-t", "ext3", "-b", "1024"}},
	{"ext3 4KiB", "jo", 4096, []string{"-t", "ext3", "-b", "4096"}},
	{"no sums", "jo", 1024, []string{"-t", "ext4", "-b", "1024", "-O", "^metadata_csum,^64bit"}},
	{"no sums 64-bit", "jo", 1024, []string{"-t", "ext4", "-b", "1024", "-O", "^metadata_csum,64bit"}},
	{"v2", "jo -c -v 2", 1024, []string{"-t", "ext4", "-b", "1024", "-O", "metadata_csum,^64bit"}},
	{"v2 64-bit", "jo -c -v 2", 1024, []string{"-t", "ext4", "-b", "1024", "-O", "metadata_csum,64bit"}},
	{"v3", "jo -c -v 3", 1024, []string{"-t", "ext4", "-b", "1024", "-O", "metadata_csum,^64bit"}},
	{"v3 64-bit", "jo -c -v 3", 4096, []string{"-t", "ext4", "-b", "4096", "-O", "metadata_csum,64bit"}},
}

func debugfs(t *testing.T, img, commands string) string {
	t.Helper()
	cmd := exec.Command(tool(t, "debugfs"), "-w", img)
	cmd.Stdin = strings.NewReader(commands)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("debugfs: %v\n%s", err, out)
	}
	return string(out)
}

// blocksOf lists the disk blocks of a file, its data's in order.
func blocksOf(t *testing.T, img, name string) []string {
	t.Helper()
	out, err := exec.Command(tool(t, "debugfs"), "-R", "blocks "+name, img).Output() // its banner is on stderr
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(out))
}

// withJournal gives a volume a journal of three whole transactions and one
// with no commit block, on blocks of big.bin: written, written again,
// revoked, and starting with the journal's own magic number.
func withJournal(t *testing.T, img, open string, block int) {
	t.Helper()
	dir, b := t.TempDir(), blocksOf(t, img, "/big.bin")
	file := func(name string, n int, fill byte) string {
		p := filepath.Join(dir, name)
		data := bytes.Repeat([]byte{fill}, n*block)
		copy(data[(n-1)*block:], "\xC0\x3B\x39\x98") // escaped in the log
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	list := func(n ...int) string {
		var out []string
		for _, i := range n {
			out = append(out, b[i])
		}
		return strings.Join(out, ",")
	}
	debugfs(t, img, strings.Join([]string{open,
		"jw -b " + list(20, 21, 22, 23) + " " + file("one", 4, 'a'),
		"jw -b " + list(21, 24) + " " + file("two", 2, 'b'),
		"jw -r " + list(20, 24) + " /dev/null",
		"jw -c -b " + list(22, 25) + " " + file("cut", 2, 'c'),
		"jc", "q", ""}, "\n"))
}

func copyOf(t *testing.T, img string) string {
	t.Helper()
	b, err := os.ReadFile(img)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "copy.img")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func sum(t *testing.T, img string) [32]byte {
	b, err := os.ReadFile(img)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

func read(t *testing.T, f fs.FS, name string) []byte {
	t.Helper()
	b, err := fs.ReadFile(f, name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return b
}

func TestReplay(t *testing.T) {
	src := tree(t)
	for _, tc := range journals {
		t.Run(tc.name, func(t *testing.T) {
			img := image(t, src, tc.opts...)
			withJournal(t, img, tc.open, tc.block)
			judged := copyOf(t, img)
			exec.Command(tool(t, "e2fsck"), "-fy", judged).Run() // exit 1: it changed something
			fsck(t, judged, "e2fsck's own replay")
			clean, _ := mount(t, judged)
			want := read(t, clean, "big.bin")
			if bytes.Equal(want, bigData()) || bytes.IndexByte(want, 'c') >= 0 && bytes.Contains(want, bytes.Repeat([]byte{'c'}, tc.block/2)) {
				t.Fatal("the journal is not what this test meant to write")
			}

			before := sum(t, img)
			fsys, _ := mount(t, img)
			if r := fsys.Replayed; r.Transactions != 3 || r.Blocks != 3 || r.OnDisk {
				t.Errorf("replayed %+v", r)
			}
			if !bytes.Equal(read(t, fsys, "big.bin"), want) {
				t.Error("in memory: not what e2fsck's replay gives")
			}
			checkLinks(t, fsys)
			if sum(t, img) != before {
				t.Error("a read-only mount changed the disk")
			}

			rw, done := mountRW(t, img)
			if rw.Replayed.OnDisk != rw.Writable() || rw.Replayed.Transactions != 3 {
				t.Errorf("writable %v, replayed %+v", rw.Writable(), rw.Replayed)
			}
			if !bytes.Equal(read(t, rw, "big.bin"), want) {
				t.Error("mounted for writing: not what e2fsck's replay gives")
			}
			done()
			if !rw.Writable() {
				if sum(t, img) != before {
					t.Error("a volume that cannot be written was changed")
				}
				return
			}
			fsck(t, img, "after our replay")
			again, _ := mount(t, img)
			if again.Replayed != (ext2.Replay{}) || !bytes.Equal(read(t, again, "big.bin"), want) {
				t.Errorf("mounted again: replayed %+v", again.Replayed)
			}
		})
	}
}

// TestReplayCutShort loses power during our own replay, at each write.
func TestReplayCutShort(t *testing.T) {
	img := image(t, tree(t), "-t", "ext3", "-b", "1024")
	withJournal(t, img, "jo", 1024)
	fsys, _ := mount(t, img)
	want := read(t, fsys, "big.bin")
	for cut := 0; ; cut++ {
		p := copyOf(t, img)
		f, err := os.OpenFile(p, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, err = ext2.MountRW(&cutDisk{File: f, left: cut})
		f.Close()
		after, _ := mount(t, p)
		if !bytes.Equal(read(t, after, "big.bin"), want) {
			t.Fatalf("cut after %d writes: the journal's blocks are lost", cut)
		}
		if err == nil {
			if cut < 5 {
				t.Fatalf("a replay of %d writes", cut)
			}
			return
		}
	}
}

// cutDisk fails every write after the first left.
type cutDisk struct {
	*os.File
	left int
}

func (c *cutDisk) WriteAt(b []byte, off int64) (int, error) {
	if c.left--; c.left < 0 {
		return 0, os.ErrClosed
	}
	return c.File.WriteAt(b, off)
}
func (c *cutDisk) Flush() error { return nil }

// TestDamagedJournal flips bits in the log. With sums, whatever still
// mounts shows whole transactions, from the first on.
func TestDamagedJournal(t *testing.T) {
	img := image(t, tree(t), "-t", "ext4", "-b", "1024", "-O", "metadata_csum,64bit")
	withJournal(t, img, "jo -c -v 3", 1024)
	whole, err := os.ReadFile(img)
	if err != nil {
		t.Fatal(err)
	}
	log := blocksOf(t, img, "<8>")
	r, refused, short := rand.New(rand.NewSource(57)), 0, 0
	for i := range 400 {
		b := bytes.Clone(whole)
		blk, _ := strconv.Atoi(log[r.Intn(14)]) // its superblock and the four transactions
		b[blk*1024+r.Intn(1024)] ^= 1 << r.Intn(8)
		fsys, err := ext2.Mount(bytes.NewReader(b))
		if err != nil {
			refused++
			continue
		}
		if fsys.Replayed.Transactions < 3 {
			short++
		}
		if _, err := fs.ReadFile(fsys, "big.bin"); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
	}
	t.Logf("400 flipped bits: %d refused, %d with fewer transactions", refused, short)
	if refused < 100 {
		t.Error("damage goes unseen")
	}
}

func TestOrphans(t *testing.T) {
	img := image(t, tree(t), "-t", "ext3", "-b", "1024")
	gone, shorter := ino(t, img, "/big.bin"), ino(t, img, "/sparse")
	debugfs(t, img, strings.Join([]string{
		"unlink /big.bin", "sif <" + gone + "> links_count 0", "sif <" + gone + "> dtime " + shorter,
		"sif <" + shorter + "> size 2000", "sif <" + shorter + "> dtime 0", "ssv last_orphan " + gone, "q", ""}, "\n"))
	fsys, done := mountRW(t, img)
	if fsys.Replayed.Orphans != 2 {
		t.Errorf("%d orphans", fsys.Replayed.Orphans)
	}
	if got := read(t, fsys, "sparse"); len(got) != 2000 {
		t.Errorf("sparse has %d bytes", len(got))
	}
	done()
	fsck(t, img, "after the orphans")
}

func ino(t *testing.T, img, name string) string {
	t.Helper()
	st := run(t, tool(t, "debugfs"), "-R", "stat "+name, img)
	_, rest, _ := strings.Cut(st, "Inode: ")
	return strings.Fields(rest)[0]
}
