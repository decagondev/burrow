package exfat

// runs.go - where a file's clusters are: runs of clusters that lie in a row,
// from one run when the file has no FAT chain, or by following the FAT, read
// in pieces (never held whole: a 2 TB volume's is 64 MiB). A run list is
// never changed once made, so a reader may use one without the volume's
// lock. Every cluster is checked against the volume before it is used.

import (
	"io"
	"sort"
	"syscall"
)

// run is n clusters on the disk from first on, the file's from at on.
type run struct{ at, first, n uint32 }

func countOf(runs []run) uint32 {
	if len(runs) == 0 {
		return 0
	}
	last := runs[len(runs)-1]
	return last.at + last.n
}

// joined is runs with n clusters from first on after them, as a new list.
func joined(runs []run, first, n uint32) []run {
	out := append(make([]run, 0, len(runs)+1), runs...)
	if len(out) > 0 {
		if last := &out[len(out)-1]; last.first+last.n == first {
			last.n += n
			return out
		}
	}
	return append(out, run{countOf(runs), first, n})
}

// cut is the first keep clusters of runs, and what lies after them.
func cut(runs []run, keep uint32) (kept, rest []run) {
	for _, r := range runs {
		switch {
		case r.at+r.n <= keep:
			kept = append(kept, r)
		case r.at >= keep:
			rest = append(rest, r)
		default:
			k := keep - r.at
			kept = append(kept, run{r.at, r.first, k})
			rest = append(rest, run{keep, r.first + k, r.n - k})
		}
	}
	return kept, rest
}

func (f *FS) clustersFor(n int64) uint32 { return uint32((n + f.clusterBytes - 1) / f.clusterBytes) }

func (f *FS) offsetOf(cluster uint32) int64 {
	return f.heapStart + int64(cluster-firstCluster)*f.clusterBytes
}

func (f *FS) inHeap(cluster, n uint32) bool {
	return cluster >= firstCluster && uint64(cluster-firstCluster)+uint64(n) <= uint64(f.clusters)
}

// oneRun is the clusters of a file without a FAT chain.
func (f *FS) oneRun(first, n uint32) ([]run, error) {
	switch {
	case n == 0:
		return nil, nil
	case !f.inHeap(first, n):
		return nil, syscall.EIO
	}
	return []run{{0, first, n}}, nil
}

const fatPieceBytes = 16 << 10

// chain follows the FAT from first for want clusters, or to its end when
// want is 0 (the root directory's, whose length nothing else says).
func (f *FS) chain(first, want uint32) ([]run, error) {
	var out []run
	piece, pieceAt := []byte(nil), int64(-1)
	c := first
	for n := uint32(0); want == 0 || n < want; n++ {
		if want == 0 && c == fatEnd && n > 0 {
			break
		}
		if !f.inHeap(c, 1) || n >= f.clusters { // out of range, or a loop
			return nil, syscall.EIO
		}
		if len(out) > 0 && out[len(out)-1].first+out[len(out)-1].n == c {
			out[len(out)-1].n++
		} else {
			out = append(out, run{n, c, 1})
		}
		if at := int64(c) * 4 / fatPieceBytes; at != pieceAt {
			piece = make([]byte, min(fatPieceBytes, (int64(f.clusters)+firstCluster)*4-at*fatPieceBytes))
			if _, err := f.r.ReadAt(piece, f.fatStart+at*fatPieceBytes); err != nil {
				return nil, err
			}
			pieceAt = at
		}
		c = le.Uint32(piece[int64(c)*4%fatPieceBytes:])
	}
	return out, nil
}

// eachPiece calls do for the parts of the file range [off, off+n) that lie
// in a row on the disk, with the disk offset of each.
func (f *FS) eachPiece(runs []run, off, n int64, do func(diskOff, from, n int64) error) error {
	done := int64(0)
	i := sort.Search(len(runs), func(i int) bool { return int64(runs[i].at+runs[i].n)*f.clusterBytes > off })
	for ; done < n; i++ {
		if i >= len(runs) {
			return syscall.EIO
		}
		in := off + done - int64(runs[i].at)*f.clusterBytes
		k := min(n-done, int64(runs[i].n)*f.clusterBytes-in)
		if err := do(f.offsetOf(runs[i].first)+in, done, k); err != nil {
			return err
		}
		done += k
	}
	return nil
}

func (f *FS) readRuns(runs []run, p []byte, off int64) error {
	return f.eachPiece(runs, off, int64(len(p)), func(at, from, n int64) error {
		m, err := f.r.ReadAt(p[from:from+n], at)
		if err == io.EOF && int64(m) == n {
			err = nil
		}
		return err
	})
}

// readWhole reads the first n bytes of runs, a piece at a time so that a
// length no disk stands behind fails before it costs memory.
func (f *FS) readWhole(runs []run, n int64) ([]byte, error) {
	const pieceBytes = 1 << 20
	var out []byte
	for int64(len(out)) < n {
		p := make([]byte, min(pieceBytes, n-int64(len(out))))
		if err := f.readRuns(runs, p, int64(len(out))); err != nil {
			return nil, err
		}
		out = append(out, p...)
	}
	return out, nil
}
