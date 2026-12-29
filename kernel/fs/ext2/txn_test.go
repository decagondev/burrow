package ext2_test

// txn_test.go - our own journal (W57-S05) on a disk that lies: at every
// flush, and between flushes, the power goes, and of the writes since the
// last completed flush any part is on the disk and the rest is not. The
// volume is then replayed, by us and by e2fsck, and must hold exactly what
// the last sync had, or what the one under way had: nothing half done, and
// nothing for e2fsck to mend. Docs: ADR-0021, WAVE-57-ext4.md (S05).

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"burrow/kernel/block"
	"burrow/kernel/fs/ext2"
	"burrow/kernel/fs/memfs"
)

const sector = 512

// lossyDisk is a disk with a cache of its own: data is what is safe, waiting
// what was written since the last flush.
type lossyDisk struct {
	data    []byte
	waiting []lossyWrite
	flushes int
	atFlush func() // the power may go now, before the flush does anything
}

type lossyWrite struct {
	lba uint64
	b   []byte
}

func (d *lossyDisk) SectorSize() int { return sector }
func (d *lossyDisk) Sectors() uint64 { return uint64(len(d.data) / sector) }
func (d *lossyDisk) ReadSectors(lba uint64, b []byte) error {
	copy(b, d.data[lba*sector:])
	for _, w := range d.waiting {
		for i := 0; i < len(w.b); i += sector {
			at := int64(w.lba*sector) + int64(i) - int64(lba*sector)
			if at >= 0 && at < int64(len(b)) {
				copy(b[at:], w.b[i:i+sector])
			}
		}
	}
	return nil
}
func (d *lossyDisk) WriteSectors(lba uint64, b []byte) error {
	d.waiting = append(d.waiting, lossyWrite{lba, append([]byte(nil), b...)})
	return nil
}
func (d *lossyDisk) Flush() error {
	if d.atFlush != nil {
		d.atFlush()
	}
	d.flushes++
	for _, w := range d.waiting {
		copy(d.data[w.lba*sector:], w.b)
	}
	d.waiting = nil
	return nil
}

// cut is what the disk may hold if the power goes now: each sector that
// waits is there or not, or whole writes are, or all but the last few. The
// superblock's two sectors go together: it is written in place, by Linux
// too, and no journal mends a torn one (e2fsck takes a copy of it).
func (d *lossyDisk) cut(r *rand.Rand) []byte {
	out := append([]byte(nil), d.data...)
	kind, upTo := r.Intn(4), r.Intn(len(d.waiting)+1)
	for n, w := range d.waiting {
		if kind == 0 && n >= upTo || kind == 1 && r.Intn(2) == 0 {
			continue
		}
		for i := 0; i < len(w.b); i += sector {
			at := int(w.lba) + i/sector
			if kind == 2 && at != 3 && r.Intn(2) == 0 {
				continue
			}
			if at == 3 && kind == 2 { // the superblock goes whole, sectors 2 and 3
				copy(out[2*sector:3*sector], w.b[max(i-sector, 0):])
			}
			copy(out[int(w.lba)*sector+i:], w.b[i:i+sector])
		}
	}
	return out
}

var journaled = []struct {
	name string
	opts []string
}{
	{"ext3", []string{"-t", "ext3", "-J", "size=1"}},
	{"ext4", []string{"-t", "ext4", "-J", "size=1", "-O", ext4Opts}},
	{"ext4 crc16", []string{"-t", "ext4", "-J", "size=1", "-O", "^metadata_csum,uninit_bg,^64bit"}},
}

func TestPowerCutAtAnyWrite(t *testing.T) {
	for _, v := range journaled {
		for seed := int64(1); seed <= 3; seed++ {
			t.Run(fmt.Sprintf("%s/%d", v.name, seed), func(t *testing.T) { cutEverywhere(t, v.opts, seed) })
		}
	}
}

func cutEverywhere(t *testing.T, opts []string, seed int64) {
	data, err := os.ReadFile(blank(t, opts...))
	if err != nil {
		t.Fatal(err)
	}
	d, r := &lossyDisk{data: data}, rand.New(rand.NewSource(seed))
	c := block.NewWriteBackCache(d, 1<<20, 64<<10) // it writes early, in disk order
	e, err := ext2.MountRW(cachedDisk{block.ReaderAt(c), block.WriterAt(c), c})
	if err != nil {
		t.Fatal(err)
	}
	m := memfs.New()
	m.Mkdir("lost+found", 0o700, when)
	m.Mkdir("indexed", 0o755, when)
	for i := 1; i <= 300; i++ {
		m.WriteFile("indexed/"+name(i), []byte("x"), 0o644, when)
	}
	synced := listing(t, m)
	next, cuts, syncing := synced, 0, false
	check := func() {
		if len(d.waiting) == 0 || r.Intn(3) > 0 {
			return
		}
		cuts++
		whatIsLeft(t, d.cut(r), synced, next, cuts%4 == 0)
	}
	d.atFlush = func() {
		if syncing {
			check()
		}
	}
	for round := range 80 {
		for range 1 + r.Intn(12) {
			what, ee, me := step(r, e, m)
			if (ee == nil) != (me == nil) {
				t.Fatalf("round %d, %s: ext4 %v, memfs %v", round, what, ee, me)
			}
		}
		next = synced // not asked for yet: the last sync's state must stand
		check()
		next, syncing = listing(t, m), true
		if err := e.Sync(); err != nil {
			t.Fatal(err)
		}
		synced, syncing = next, false
		check()
	}
	syncing = true
	if err := e.Quiesce(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "end.img")
	os.WriteFile(p, d.data, 0o644)
	fsck(t, p, "at the end")
	t.Logf("%d cuts, %d flushes", cuts, d.flushes)
}

// whatIsLeft mounts what a cut left: it must be one state or the other.
func whatIsLeft(t *testing.T, img []byte, a, b map[string]string, linux bool) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "cut.img")
	if err := os.WriteFile(p, img, 0o644); err != nil {
		t.Fatal(err)
	}
	if linux { // e2fsck replays it, and that alone must make it whole
		out, err := exec.Command(tool(t, "e2fsck"), "-y", "-E", "journal_only", p).CombinedOutput()
		if exitCode(err) > 1 {
			t.Fatalf("e2fsck's replay: %v\n%s", err, out)
		}
	}
	e, done := mountRW(t, p)
	if e.NoJournal != nil {
		t.Fatal(e.NoJournal)
	}
	if da := diff(listing(t, e), a); da != "" {
		if db := diff(listing(t, e), b); db != "" {
			t.Fatalf("(replayed %+v) neither the last sync:\n%.1500s\nnor the next:\n%.1500s", e.Replayed, da, db)
		}
	}
	done()
	fsck(t, p, "after a cut")
}

// TestFreedMetadataIsNotReplayed: a directory's block, written many times,
// becomes a file's data; a replay must not bring the directory back into it.
func TestFreedMetadataIsNotReplayed(t *testing.T) {
	for _, v := range journaled {
		t.Run(v.name, func(t *testing.T) {
			data, err := os.ReadFile(blank(t, v.opts...))
			if err != nil {
				t.Fatal(err)
			}
			d := &lossyDisk{data: data}
			c := block.NewWriteBackCache(d, 1<<20, 64<<10)
			e, err := ext2.MountRW(cachedDisk{block.ReaderAt(c), block.WriterAt(c), c})
			if err != nil {
				t.Fatal(err)
			}
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			for i := range 6 {
				dir := fmt.Sprint("dir", i)
				must(e.Mkdir(dir, 0o755, when))
				for k := range 40 {
					must(e.WriteFile(fmt.Sprintf("%s/some name %d", dir, k), nil, 0o644, when))
				}
				must(e.Sync())
			}
			for i := range 6 {
				dir := fmt.Sprint("dir", i)
				for k := range 40 {
					must(e.Remove(fmt.Sprintf("%s/some name %d", dir, k)))
				}
				must(e.Remove(dir))
			}
			must(e.Sync())
			want := strings.Repeat("the file that has the blocks now ", 100000)
			must(e.WriteFile("file", []byte(want), 0o644, when))
			must(e.Sync())
			p := filepath.Join(t.TempDir(), "cut.img")
			must(os.WriteFile(p, d.data, 0o644))
			got, done := mountRW(t, p)
			if got.Replayed.Transactions == 0 {
				t.Error("nothing was replayed")
			}
			if string(read(t, got, "file")) != want {
				t.Error("the replay wrote over a file")
			}
			done()
			fsck(t, p, "after the replay")
		})
	}
}
