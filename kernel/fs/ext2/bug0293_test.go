package ext2_test

// bug0293_test.go - the root of a directory's index as Linux leaves it when
// a directory gets one: the entry that held the old block's checksum is
// still there, with the index's own sum in it. e2fsck -D, which made the
// indexes in the other tests, leaves none. Docs: BUGS_AND_MITIGATIONS.md.

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"regexp"
	"testing"
)

// linuxRoot makes the root of /indexed's index look as Linux leaves it.
func linuxRoot(t *testing.T, img string) {
	t.Helper()
	const dots, bs = 32, 1024 // where the root's entries start: count, limit
	le := binary.LittleEndian
	table := crc32.MakeTable(crc32.Castagnoli)
	sum := func(crc uint32, p []byte) uint32 { return ^crc32.Update(^crc, table, p) }
	st := run(t, tool(t, "debugfs"), "-R", "stat /indexed", img)
	var ino, gen uint32
	fmt.Sscan(regexp.MustCompile(`Inode: (\d+)`).FindStringSubmatch(st)[1], &ino)
	fmt.Sscan(regexp.MustCompile(`Generation: (\d+)`).FindStringSubmatch(st)[1], &gen)
	vol, err := os.ReadFile(img)
	if err != nil {
		t.Fatal(err)
	}
	seed := sum(^uint32(0), vol[1024+104:1024+120]) // the UUID
	seed = sum(sum(seed, le.AppendUint32(nil, ino)), le.AppendUint32(nil, gen))
	at := blockOf(t, img, "bmap /indexed 0", `(?m)^(\d+)`) * bs
	b := vol[at : at+bs]
	used := dots + 8*int(le.Uint16(b[dots+2:]))
	if want := sum(sum(sum(seed, b[:used]), b[bs-8:bs-4]), make([]byte, 4)); want != le.Uint32(b[bs-4:]) {
		t.Fatalf("the root's sum is %#x, not %#x", le.Uint32(b[bs-4:]), want)
	}
	copy(b[bs-12:], []byte{0, 0, 0, 0, 12, 0, 0, 0xDE})
	le.PutUint32(b[bs-4:], sum(sum(sum(seed, b[:used]), b[bs-8:bs-4]), make([]byte, 4)))
	if err := os.WriteFile(img, vol, 0o644); err != nil {
		t.Fatal(err)
	}
	fsck(t, img, "with Linux's index")
}

func TestBUG0293IndexRootWithAnOldTail(t *testing.T) {
	img := blank(t, "-t", "ext4", "-O", "metadata_csum,^64bit,^extent")
	linuxRoot(t, img)
	r, _ := mount(t, img)
	if l, err := fs.ReadDir(r, "indexed"); err != nil || len(l) != 300 {
		t.Fatalf("reading: %d names, %v", len(l), err)
	}
	e, done := mountRW(t, img)
	if err := e.WriteFile("indexed/new", []byte("x"), 0o644, when); err != nil { // into the root's own room
		t.Fatal(err)
	}
	done()
	fsck(t, img, "after a small change")
	e, done = mountRW(t, img)
	for i := 1; i <= 300; i++ {
		if err := e.Remove("indexed/" + name(i)); err != nil {
			t.Fatal(err)
		}
	}
	done()
	fsck(t, img, "after the removals")
}

// TestBUG0293RemovalFirst: a change that does not touch the root's block.
func TestBUG0293RemovalFirst(t *testing.T) {
	img := blank(t, "-t", "ext4", "-O", "metadata_csum,^64bit,^extent")
	linuxRoot(t, img)
	e, done := mountRW(t, img)
	if err := e.Remove("indexed/" + name(200)); err != nil {
		t.Fatal(err)
	}
	done()
	fsck(t, img, "after a removal")
}
