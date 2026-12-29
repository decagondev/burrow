package exfat

// alloc.go - clusters taken and given back, and the order in which a file's
// growth reaches the disk. The bitmap changes in memory first; flushBitmap
// writes its changed sectors. A file stays one run without a FAT chain
// while its next cluster is free; growing out of the run writes the chain
// for the whole file before its entry set says there is one (PIT-228).
// Never leaves an entry set naming clusters the bitmap has free.

import (
	"syscall"
)

func (f *FS) taken(i uint32) bool { return f.bitmap[i/8]&(1<<(i%8)) != 0 }

// mark sets the bitmap for n clusters from first on.
func (f *FS) mark(first, n uint32, used bool) {
	for i := first - firstCluster; i < first-firstCluster+n; i++ {
		if used {
			f.bitmap[i/8] |= 1 << (i % 8)
		} else {
			f.bitmap[i/8] &^= 1 << (i % 8)
		}
	}
	for s := int64(first-firstCluster) / 8 / f.sectorBytes; s <= int64(first-firstCluster+n-1)/8/f.sectorBytes; s++ {
		f.bmDirty[s] = true
	}
	if used {
		f.free -= n
	} else {
		f.free += n
	}
}

// freeRun is the longest run of free clusters (indices from 0) that a
// search from the cursor meets, ending the search at one of want.
func (f *FS) freeRun(want uint32) (at, n uint32) {
	start := f.nextFree
	if start >= f.clusters {
		start = 0
	}
	for _, part := range [2][2]uint32{{start, f.clusters}, {0, start}} {
		for i := part[0]; i < part[1]; {
			if i%8 == 0 && f.bitmap[i/8] == 0xFF {
				i += 8
				continue
			}
			if f.taken(i) {
				i++
				continue
			}
			j := i
			for j < part[1] && j-i < want && !f.taken(j) {
				j++
			}
			if j-i > n {
				at, n = i, j-i
			}
			if n >= want {
				return at, n
			}
			i = j
		}
	}
	return at, n
}

// alloc takes want clusters, the ones after runs first; ENOSPC when there
// are fewer, with nothing taken. The new list holds runs and the new ones.
func (f *FS) alloc(runs []run, want uint32) ([]run, error) {
	if want > f.free {
		return nil, syscall.ENOSPC
	}
	if len(runs) > 0 {
		last := runs[len(runs)-1]
		next, n := last.first+last.n, uint32(0)
		for n < want && f.inHeap(next+n, 1) && !f.taken(next+n-firstCluster) {
			n++
		}
		if n > 0 {
			f.mark(next, n, true)
			runs, want = joined(runs, next, n), want-n
		}
	}
	for want > 0 {
		at, n := f.freeRun(want)
		if n == 0 { // free is wrong: the bitmap says there is nothing
			f.free = 0
			return nil, syscall.ENOSPC
		}
		f.mark(at+firstCluster, n, true)
		f.nextFree = at + n
		runs, want = joined(runs, at+firstCluster, n), want-n
	}
	return runs, nil
}

// release gives clusters back; the bitmap goes to the disk with flushBitmap.
func (f *FS) release(runs []run) {
	for _, r := range runs {
		f.mark(r.first, r.n, false)
	}
}

func (f *FS) flushBitmap() error {
	for s := range f.bmDirty {
		b := make([]byte, f.sectorBytes)
		copy(b, f.bitmap[s*f.sectorBytes:])
		if err := f.writeRuns(f.bmRuns, b, s*f.sectorBytes); err != nil {
			return err
		}
		delete(f.bmDirty, s)
	}
	return nil
}

// put is every write to the disk: a failure stops all later ones, since
// what is in memory may no longer be what is on the disk.
func (f *FS) put(b []byte, off int64) error {
	if f.broken != nil {
		return f.broken
	}
	if _, err := f.disk.WriteAt(b, off); err != nil {
		f.broken = err
		return err
	}
	return nil
}

func (f *FS) writeRuns(runs []run, p []byte, off int64) error {
	return f.eachPiece(runs, off, int64(len(p)), func(at, from, n int64) error { return f.put(p[from:from+n], at) })
}

func (f *FS) zeroRuns(runs []run, off, end int64) error {
	const pieceBytes = 1 << 20
	zeros := make([]byte, min(pieceBytes, max(end-off, 0)))
	for off < end {
		n := min(int64(len(zeros)), end-off)
		if err := f.writeRuns(runs, zeros[:n], off); err != nil {
			return err
		}
		off += n
	}
	return nil
}

// link writes the FAT entries of the file's clusters from index from on:
// each names the next, the last one the end.
func (f *FS) link(runs []run, from uint32) error {
	const pieceEntries = 16 << 10
	_, rest := cut(runs, from)
	for i, r := range rest {
		after := uint32(fatEnd)
		if i+1 < len(rest) {
			after = rest[i+1].first
		}
		for done := uint32(0); done < r.n; {
			k := min(r.n-done, pieceEntries)
			b := make([]byte, 0, 4*k)
			for c := r.first + done; c < r.first+done+k; c++ {
				next := c + 1
				if c == r.first+r.n-1 {
					next = after
				}
				b = le.AppendUint32(b, next)
			}
			if err := f.put(b, f.fatStart+4*int64(r.first+done)); err != nil {
				return err
			}
			done += k
		}
	}
	return nil
}

// adopt makes runs n's clusters, once their data is written: the new
// clusters' FAT entries, the bitmap, then the link from the old last
// cluster. The caller writes n's entry set after it. A file that was one
// run and is one still gets no chain; one that no longer is gets it whole.
func (f *FS) adopt(n *node, runs []run) error {
	had := countOf(n.runs)
	contig := len(runs) == 1 && (n.contig || had == 0) && n.set != nil
	if !contig {
		from := had
		if n.contig {
			from = 0
		}
		if err := f.link(runs, from); err != nil {
			return err
		}
	}
	if err := f.flushBitmap(); err != nil {
		return err
	}
	if !contig && had > 0 && !n.contig && countOf(runs) > had {
		last, added := n.runs[len(n.runs)-1], uint32(0)
		if _, rest := cut(runs, had); len(rest) > 0 {
			added = rest[0].first
		}
		if err := f.put(le.AppendUint32(nil, added), f.fatStart+4*int64(last.first+last.n-1)); err != nil {
			return err
		}
	}
	n.contig, n.runs, n.mapped = contig, runs, true
	n.first = 0
	if len(runs) > 0 {
		n.first = runs[0].first
	}
	return nil
}

// shrink gives back n's clusters from keep on, its size (and valid) already
// the caller's new ones: the entry set first, then the chain's new end,
// then the bitmap, so that no set ever names a free cluster.
func (f *FS) shrink(n *node, keep uint32) error {
	kept, rest := cut(n.runs, keep)
	if len(rest) == 0 {
		return f.writeSet(n)
	}
	n.runs = kept
	if keep == 0 {
		n.first, n.contig = 0, false
	}
	if err := f.writeSet(n); err != nil {
		return err
	}
	if keep > 0 && !n.contig {
		if err := f.link(kept, keep-1); err != nil {
			return err
		}
	}
	f.release(rest)
	return f.flushBitmap()
}
