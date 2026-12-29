package ntfs

// damage_test.go - volumes with wrong bytes in the places that matter: an
// error or some tree, never a panic, a hang or a huge allocation. The same
// for LZNT1 on its own.

import (
	"bytes"
	"io"
	"io/fs"
	"math/rand"
	"runtime"
	"testing"
	"time"
)

// readAll reads a volume to its end, or a part of what claims to be huge.
func readAll(f *FS) (files int) {
	seen := 0
	fs.WalkDir(f, ".", func(name string, e fs.DirEntry, err error) error {
		if seen++; seen > 5000 { // a directory damaged into its own child
			return fs.SkipAll
		}
		if err != nil {
			return nil
		}
		f.ReadLink(name)
		if h, err := f.Open(name); err == nil && !e.IsDir() {
			if n, err := io.Copy(io.Discard, io.LimitReader(h, 4<<20)); err == nil && n > 0 {
				files++
			}
			if s, isFile := h.(io.Seeker); isFile { // a link may lead to a directory
				s.Seek(-100, io.SeekEnd)
				h.Read(make([]byte, 200))
			}
		}
		return nil
	})
	f.Space()
	return files
}

func TestDamagedVolumes(t *testing.T) {
	img := image(t)
	f := mount(t, img)
	mft := f.mft.extents[0].lcn * f.clusterBytes
	records := f.mft.size / f.recordBytes
	e, err := f.walk("many", true)
	must(t, err)
	m, err := f.meta(e.ref)
	must(t, err)
	many, err := f.stream(m.attrs, typeIndexAlloc, indexName)
	must(t, err)
	index := many.extents[0].lcn * f.clusterBytes
	mounted, files := 0, 0
	for seed := int64(0); seed < 600; seed++ {
		r := rand.New(rand.NewSource(seed))
		bad := bytes.Clone(img)
		for i := 0; i < 1+r.Intn(30); i++ {
			value := byte(r.Int())
			if r.Intn(3) == 0 {
				value = []byte{0, 1, 0x7F, 0x80, 0xFF}[r.Intn(5)]
			}
			switch rec := mft + r.Int63n(records)*f.recordBytes; r.Intn(20) {
			case 0:
				bad[bsSectorBytes+r.Intn(0x48-bsSectorBytes)] = value
			case 1, 2: // the volume's own records
				bad[mft+r.Int63n(firstUserRec)*f.recordBytes+r.Int63n(0x180)] = value
			case 3, 4, 5:
				bad[index+r.Int63n(int64(many.extents[0].n)*f.clusterBytes)] = value
			default:
				bad[rec+r.Int63n(0x200)] = value
			}
		}
		start := time.Now()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if g, err := Mount(bytes.NewReader(bad)); err == nil {
			mounted++
			files += readAll(g)
		}
		runtime.ReadMemStats(&after)
		if d := time.Since(start); d > 20*time.Second {
			t.Errorf("seed %d took %v", seed, d)
		}
		if n := after.TotalAlloc - before.TotalAlloc; n > 1<<30 {
			t.Errorf("seed %d allocated %d MiB", seed, n>>20)
		}
	}
	if mounted < 200 || files < 5000 {
		t.Errorf("%d of 600 volumes mounted, %d files read: too great a damage to test anything", mounted, files)
	}
}

// TestLoops: an index whose block is its own child ends.
func TestLoops(t *testing.T) {
	img := image(t)
	f := mount(t, img)
	e, err := f.walk("many", true)
	must(t, err)
	m, err := f.meta(e.ref)
	must(t, err)
	s, err := f.stream(m.attrs, typeIndexAlloc, indexName)
	must(t, err)
	at := s.extents[0].lcn * f.clusterBytes
	entry := at + ibHeader + int64(le.Uint32(img[at+ibHeader+ihEntries:]))
	img[entry+ieFlags] |= entrySubnode
	n := int64(le.Uint16(img[entry+ieLength:]))
	le.PutUint64(img[entry+n-8:], le.Uint64(img[at+ibVCN:]))
	if ents, err := fs.ReadDir(mount(t, img), "many"); err == nil {
		t.Errorf("an index that leads back to itself: %d names", len(ents))
	}
}

func TestLZNT1(t *testing.T) {
	// the example of [MS-XCA] 3.3
	in := []byte{0x38, 0xb0, 0x88, 0x46, 0x23, 0x20, 0x00, 0x20, 0x47, 0x20, 0x41, 0x00, 0x10, 0xa2, 0x47, 0x01,
		0xa0, 0x45, 0x20, 0x44, 0x00, 0x08, 0x45, 0x01, 0x50, 0x79, 0x00, 0xc0, 0x45, 0x20, 0x05, 0x24,
		0x13, 0x88, 0x05, 0xb4, 0x02, 0x4a, 0x44, 0xef, 0x03, 0x58, 0x02, 0x8c, 0x09, 0x16, 0x01, 0x48,
		0x45, 0x00, 0xbe, 0x00, 0x9e, 0x00, 0x04, 0x01, 0x18, 0x90, 0x00}
	want := "F# F# G A A G F# E D D E F# F# E E F# F# G A A G F# E D D E F# E D D E E F# D E F# G F# D E F# G F# E D E A F# F# G A A G F# E D D E F# E D D\x00"
	out := make([]byte, len(want)+5)
	if err := unpackLZNT1(out, in); err != nil || string(out) != want+"\x00\x00\x00\x00\x00" {
		t.Errorf("%q, %v", out, err)
	}
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 20000; i++ {
		b := make([]byte, r.Intn(200))
		r.Read(b)
		if len(b) > 1 {
			le.PutUint16(b, uint16(0xB000|r.Intn(200)))
		}
		unpackLZNT1(make([]byte, r.Intn(9000)), b)
	}
}
