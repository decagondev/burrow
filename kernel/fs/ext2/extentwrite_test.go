package ext2_test

// extentwrite_test.go - trees of extents written (W57-S04): blocks written
// in every order and files cut, beside a slice in memory, until the tree
// is three levels deep and down again; blocks set aside and never written;
// a full volume; orphans in Linux's orphan file. e2fsck -fn after each.
// Docs: WAVE-57-ext4.md (S04).

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const ext4Opts = "metadata_csum,64bit,orphan_file"

func big4(t *testing.T, size string) string {
	t.Helper()
	img := filepath.Join(t.TempDir(), "big.img")
	run(t, tool(t, "mke2fs"), "-q", "-F", "-t", "ext4", "-b", "1024", "-J", "size=1", "-O", ext4Opts, "-E", "root_owner=0:0", img, size)
	return img
}

func TestExtentTreeGrowsAndShrinks(t *testing.T) {
	const blocks, bs = 16000, 1024
	for seed, order := range []func(r *rand.Rand) []int{
		func(r *rand.Rand) []int { return r.Perm(blocks / 2) },
		func(*rand.Rand) []int { // backwards
			out := make([]int, blocks/2)
			for i := range out {
				out[i] = blocks/2 - 1 - i
			}
			return out
		},
		func(*rand.Rand) []int { // forwards
			out := make([]int, blocks/2)
			for i := range out {
				out[i] = i
			}
			return out
		},
	} {
		img := big4(t, "32M")
		e, done := mountRW(t, img)
		if err := e.WriteFile("f", nil, 0o644, when); err != nil {
			t.Fatal(err)
		}
		b, r, model := open(t, e, "f"), rand.New(rand.NewSource(int64(seed))), []byte(nil)
		write := func(at int, p []byte) {
			t.Helper()
			if n, err := b.WriteAt(p, int64(at)); err != nil || n != len(p) {
				t.Fatalf("order %d: %d bytes at %d: %d, %v", seed, len(p), at, n, err)
			}
			if end := at + len(p); end > len(model) {
				model = append(model, make([]byte, end-len(model))...)
			}
			copy(model[at:], p)
		}
		for _, i := range order(r) { // every other block: no two can join
			write(2*i*bs, bytes.Repeat([]byte{byte(1 + i%255)}, bs))
		}
		same := func(what string) {
			t.Helper()
			if got := readAll(t, b); !bytes.Equal(got, model) {
				t.Fatalf("order %d: %s: the file differs", seed, what)
			}
			if err := e.Quiesce(); err != nil {
				t.Fatal(err)
			}
			fsck(t, img, what)
		}
		same("every other block")
		if out := run(t, tool(t, "debugfs"), "-R", "dump_extents /f", img); !strings.Contains(out, " 2/ 2 ") {
			t.Fatalf("order %d: the tree is not three levels deep:\n%.300s", seed, out)
		}
		for range 2000 { // the holes, some of them: extents join
			write((1+2*r.Intn(blocks/2))*bs-r.Intn(bs), bytes.Repeat([]byte{0xEE}, 1+r.Intn(3*bs)))
		}
		same("holes filled")
		for len(model) > 0 {
			size := max(0, len(model)-1-r.Intn(4<<20))
			if err := b.Truncate(int64(size)); err != nil {
				t.Fatal(err)
			}
			model = model[:size]
			same("cut")
		}
		write(5000, []byte("again"))
		same("from nothing")
		done()
	}
}

// TestUnwrittenExtentsAreWritten writes into blocks Linux set aside.
func TestUnwrittenExtentsAreWritten(t *testing.T) {
	img := big4(t, "16M")
	debugfs(t, img, "write /dev/null f\nfallocate f 0 199\nsif f size 204800\nq\n")
	e, done := mountRW(t, img)
	b, err := e.OpenBlocks("f")
	if err != nil {
		t.Fatal(err)
	}
	model, r := make([]byte, 200<<10), rand.New(rand.NewSource(4))
	free := e.Space().Free
	for range 400 {
		at := r.Intn(len(model) - 1)
		p := make([]byte, min(1+r.Intn(3000), len(model)-at))
		r.Read(p)
		if n, err := b.WriteAt(p, int64(at)); err != nil || n != len(p) {
			t.Fatal(n, err)
		}
		copy(model[at:], p)
		if got := readAll(t, b); !bytes.Equal(got, model) {
			t.Fatal("the file differs")
		}
	}
	if used := free - e.Space().Free; used > 8<<10 { // the tree's own blocks
		t.Errorf("%d bytes taken for blocks that were set aside already", used)
	}
	done()
	fsck(t, img, "after writing what was set aside")
}

// TestBUG0292FullVolumeLosesNoBlocks fills a volume with files in pieces:
// a write that finds no block gives back the node it took.
func TestBUG0292FullVolumeLosesNoBlocks(t *testing.T) {
	for _, opts := range [][]string{nil, {"-t", "ext4", "-O", ext4Opts}} {
		img := blank(t, opts...)
		e, done := mountRW(t, img)
		if err := e.WriteFile("one", []byte{1}, 0o644, when); err != nil {
			t.Fatal(err)
		}
		b, full := open(t, e, "f"), 0
		for i := 0; full < 40; i++ { // far apart: each needs a table of its own
			if _, err := b.WriteAt([]byte{1}, int64(i)*300<<10); err != nil {
				full++
			}
		}
		for i := range int64(9 << 10) { // what is left, block by block
			b.WriteAt([]byte{1}, i<<10)
		}
		if free := e.Space().Free; free > 1<<10 {
			t.Fatalf("%d bytes still free", free)
		}
		if err := e.Remove("one"); err != nil { // one block free: enough for a table, not for the data too
			t.Fatal(err)
		}
		b.WriteAt([]byte{1}, 60<<20)
		done()
		fsck(t, img, "a full volume")
	}
}

// putOrphans writes list, with its tail, as the orphan file's block at.
func putOrphans(t *testing.T, img, at, ino string, list []byte) {
	t.Helper()
	le := binary.LittleEndian
	crc := func(c uint32, p []byte) uint32 { return ^crc32.Update(^c, crc32.MakeTable(crc32.Castagnoli), p) }
	f, err := os.OpenFile(img, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sb := make([]byte, 1024)
	f.ReadAt(sb, 1024)
	seed := crc(^uint32(0), sb[104:120])
	if le.Uint32(sb[96:])&0x2000 != 0 { // metadata_csum_seed
		seed = le.Uint32(sb[0x270:])
	}
	num := func(s string) uint32 { n, _ := strconv.ParseUint(s, 10, 32); return uint32(n) }
	_, gen, _ := strings.Cut(run(t, tool(t, "debugfs"), "-R", "stat <"+ino+">", img), "Generation: ")
	seed = crc(crc(seed, le.AppendUint32(nil, num(ino))), le.AppendUint32(nil, num(strings.Fields(gen)[0])))
	sum := crc(crc(seed, le.AppendUint64(nil, uint64(num(at)))), list)
	b := le.AppendUint32(le.AppendUint32(bytes.Clone(list), 0x0B10CA04), sum)
	if _, err := f.WriteAt(b, int64(num(at))*1024); err != nil {
		t.Fatal(err)
	}
}

func TestOrphanFile(t *testing.T) {
	src := tree(t)
	img := image(t, src, "-t", "ext4", "-b", "1024", "-O", ext4Opts)
	gone, shorter := ino(t, img, "/big.bin"), ino(t, img, "/sparse")
	dir := t.TempDir()
	block := make([]byte, 1024-8)
	for i, s := range []string{gone, shorter} {
		n, _ := strconv.ParseUint(s, 10, 32)
		binary.LittleEndian.PutUint32(block[40*i:], uint32(n))
	}
	list := filepath.Join(dir, "list")
	os.WriteFile(list, block, 0o644)
	_, rest, _ := strings.Cut(run(t, tool(t, "dumpe2fs"), "-h", img), "Orphan file inode:")
	orphanIno := strings.Fields(rest)[0]
	at := blocksOf(t, img, "<"+orphanIno+">")[0]
	debugfs(t, img, strings.Join([]string{
		"unlink /big.bin", "sif <" + gone + "> links_count 0", "sif <" + shorter + "> size 2000",
		"feature orphan_present", "q", ""}, "\n"))
	putOrphans(t, img, at, orphanIno, block)
	fsys, done := mountRW(t, img)
	if fsys.Replayed.Orphans != 2 {
		t.Errorf("%d orphans", fsys.Replayed.Orphans)
	}
	if got, err := fs.ReadFile(fsys, "sparse"); err != nil || len(got) != 2000 {
		t.Errorf("sparse: %d bytes, %v", len(got), err)
	}
	done()
	fsck(t, img, "after the orphan file")
}
