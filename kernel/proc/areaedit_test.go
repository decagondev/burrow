package proc

// areaedit_test.go - BUG-0274: changes to the list of areas are spliced in
// place. A long list must not make a small change allocate the whole list
// again; neighbours alike merge; and after any run of changes the list says
// of every page what a page-by-page model says.

import (
	"bytes"
	"math/rand"
	"testing"
)

const testBase = uint64(0x1000_0000)

func TestBUG0274ASmallChangeCopiesNoList(t *testing.T) {
	m := &Mem{}
	for i := uint64(0); i < 4000; i++ { // every other page: nothing merges
		if err := m.Reserve(testBase+2*i*PageSize, PageSize, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.areas) != 4000 {
		t.Fatalf("%d areas, want 4000", len(m.areas))
	}
	hole := testBase + 4001*PageSize
	m.Reserve(hole, PageSize, ProtWrite, false) // room for one more
	r := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			m.Unmap(hole, PageSize)
			m.Reserve(hole, PageSize, ProtWrite, false)
		}
	})
	if r.AllocedBytesPerOp() > 4096 { // the whole list is some 400 KiB, and was copied four times
		t.Errorf("an munmap and an mmap beside 4000 areas allocate %d bytes", r.AllocedBytesPerOp())
	}
}

func TestBUG0274NeighboursAlikeMerge(t *testing.T) {
	m := &Mem{}
	add := func(page uint64, a area) {
		a.start, a.end = testBase+page*PageSize, testBase+(page+1)*PageSize
		m.replaceAreasLocked(a.start, a.end, a)
	}
	rw := area{prot: ProtWrite}
	add(0, rw)
	add(2, rw)
	add(1, rw) // joins both
	if len(m.areas) != 1 || m.areas[0].end != testBase+3*PageSize {
		t.Fatalf("three alike neighbours: %+v", m.areas)
	}
	m.reprotect(testBase+PageSize, testBase+2*PageSize, 0, true)
	if len(m.areas) != 3 {
		t.Fatalf("mprotect of the middle: %d areas, want 3", len(m.areas))
	}
	m.reprotect(testBase+PageSize, testBase+2*PageSize, rw.prot, false)
	if len(m.areas) != 1 {
		t.Errorf("protected back: %d areas, want 1", len(m.areas))
	}
	f := bytes.NewReader(make([]byte, 8*PageSize))
	for i, a := range []area{{prot: rw.prot, file: f}, {prot: rw.prot, file: f}, {prot: rw.prot, locked: true}, {prot: rw.prot, noDump: true}} {
		add(uint64(3+i), a) // files, and anonymous areas that differ, stay apart
	}
	if len(m.areas) != 5 {
		t.Errorf("%d areas, want 5 apart: %+v", len(m.areas), m.areas)
	}
}

func TestBUG0274AreasAgainstAModel(t *testing.T) {
	const pages = 64
	rng := rand.New(rand.NewSource(274))
	f := bytes.NewReader(make([]byte, pages*PageSize))
	m := &Mem{}
	model := make([]area, pages) // end 0: no area; off is the page's own
	for step := 0; step < 20000; step++ {
		lo := uint64(rng.Intn(pages))
		hi := lo + 1 + uint64(rng.Intn(int(min(pages-lo, 9))))
		va, end := testBase+lo*PageSize, testBase+hi*PageSize
		switch op := rng.Intn(4); op {
		case 0, 1: // mmap, of memory or of the file
			a := area{start: va, end: end, prot: Prot(rng.Intn(4))}
			if op == 1 {
				a.file, a.off = f, int64(rng.Intn(8))*PageSize
			}
			m.replaceAreasLocked(va, end, a)
			for p := lo; p < hi; p++ {
				model[p] = a.slice(testBase+p*PageSize, testBase+(p+1)*PageSize)
			}
		case 2: // munmap
			m.replaceAreasLocked(va, end)
			clear(model[lo:hi])
		case 3: // mprotect
			prot, none := Prot(rng.Intn(4)), rng.Intn(3) == 0
			m.reprotect(va, end, prot, none)
			for p := lo; p < hi; p++ {
				if model[p].end != 0 {
					model[p].prot, model[p].none = prot, none
				}
			}
		}
		for i, a := range m.areas {
			if a.start >= a.end || i > 0 && (m.areas[i-1].end > a.start || m.areas[i-1].joins(a)) {
				t.Fatalf("step %d: area %d empty, out of order or not merged: %+v", step, i, m.areas)
			}
		}
		for p := range model {
			at := testBase + uint64(p)*PageSize
			got, ok := m.areaAt(at)
			if want := model[p]; ok != (want.end != 0) || ok && (got.prot != want.prot || got.none != want.none ||
				got.file != want.file || got.file != nil && got.slice(at, at+PageSize).off != want.off) {
				t.Fatalf("step %d page %d: %+v (%v), want %+v", step, p, got, ok, want)
			}
		}
	}
}
