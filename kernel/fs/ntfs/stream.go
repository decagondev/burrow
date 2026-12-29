package ntfs

// stream.go - an attribute's bytes: inside its record, or in clusters that
// its run lists name, in pieces when the file is in many. A run without a
// place on the disk is a hole and reads as zeros, as does everything past
// the initialized size. A compressed stream is read a unit (16 clusters) at
// a time: a unit with all its clusters is stored plain, one with none is
// zeros, one with some is LZNT1 (lznt1.go); the last one unpacked is kept,
// so that reading a file in small steps unpacks each once. Many readers may
// use a stream at once.

import (
	"io"
	"sort"
	"sync"
	"syscall"
)

// extent is n clusters of a stream from vcn on, at lcn on the disk.
type extent struct {
	vcn, n uint64
	lcn    int64 // hole when negative
}

const hole = -1

type stream struct {
	f       *FS
	value   []byte // resident
	extents []extent
	size    int64
	written int64  // the initialized size
	unit    uint64 // clusters in a compression unit, 0 for none
	flags   uint16

	unpackMu sync.Mutex
	unpacked []byte // the unit at cluster unitAt, or nil
	unitAt   uint64
}

// stream puts together the attribute of a kind and name; nil without one.
func (f *FS) stream(attrs []attr, kind uint32, name string) (*stream, error) {
	var pieces []attr
	for _, a := range attrs {
		if a.kind == kind && a.name == name {
			pieces = append(pieces, a)
		}
	}
	if len(pieces) == 0 {
		return nil, nil
	}
	first := pieces[0]
	if !first.nonRes {
		return &stream{f: f, value: first.value, size: int64(len(first.value)), written: int64(len(first.value)), flags: first.flags}, nil
	}
	sort.SliceStable(pieces, func(i, j int) bool { return pieces[i].startVCN < pieces[j].startVCN })
	first = pieces[0]
	s := &stream{f: f, size: first.size, written: min(first.initializedAt, first.size), flags: first.flags}
	next := uint64(0)
	for _, p := range pieces {
		if !p.nonRes || p.startVCN != next {
			return nil, damaged("a stream with a piece missing at cluster %d", next)
		}
		ext, end, err := f.decodeRuns(p.runs, next)
		if err != nil {
			return nil, err
		}
		if end != p.lastVCN+1 {
			return nil, damaged("runs of %d clusters, %d expected", end, p.lastVCN+1)
		}
		s.extents = append(s.extents, ext...)
		next = end
	}
	if uint64(s.size) > next*uint64(f.clusterBytes) {
		return nil, damaged("%d bytes in %d clusters", s.size, next)
	}
	if first.flags&attrCompressed != 0 && first.unitShift != 0 {
		if first.unitShift > 8 || int64(1)<<first.unitShift*f.clusterBytes > maxUnitBytes {
			return nil, damaged("compression units of 2^%d clusters", first.unitShift)
		}
		s.unit = 1 << first.unitShift
	}
	return s, nil
}

// maxUnitBytes: 16 clusters of at most 4 KiB, which is all NTFS compresses.
const maxUnitBytes = 64 << 10

// decodeRuns reads a run list that starts at vcn, and gives where it ends.
func (f *FS) decodeRuns(b []byte, vcn uint64) ([]extent, uint64, error) {
	var out []extent
	lcn := int64(0)
	for len(b) > 0 && b[0] != 0 {
		nLen, nOff := int(b[0]&0xF), int(b[0]>>4)
		if nLen == 0 || nLen > 8 || nOff > 8 || 1+nLen+nOff > len(b) {
			return nil, 0, damaged("a run of %d and %d bytes", nLen, nOff)
		}
		n := uint64(signed(b[1 : 1+nLen]))
		if n == 0 || n > 1<<48 || vcn > 1<<48 {
			return nil, 0, damaged("a run of %d clusters", n)
		}
		e := extent{vcn, n, hole}
		if nOff > 0 {
			lcn += signed(b[1+nLen : 1+nLen+nOff])
			if lcn < 0 || uint64(lcn) > f.clusters || n > f.clusters-uint64(lcn) {
				return nil, 0, damaged("a run at cluster %d of %d", lcn, f.clusters)
			}
			e.lcn = lcn
		}
		out = append(out, e)
		vcn += n
		b = b[1+nLen+nOff:]
	}
	return out, vcn, nil
}

// signed is a little-endian number of up to 8 bytes with its sign.
func signed(b []byte) int64 {
	v := int64(int8(b[len(b)-1]))
	for i := len(b) - 2; i >= 0; i-- {
		v = v<<8 | int64(b[i])
	}
	return v
}

func (s *stream) readFull(p []byte, off int64) error {
	n, err := s.ReadAt(p, off)
	if n == len(p) {
		return nil
	}
	if err == nil || err == io.EOF {
		return damaged("a stream ends at %d", s.size)
	}
	return err
}

// ReadAt implements io.ReaderAt.
func (s *stream) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, syscall.EINVAL
	}
	want := p[:max(0, min(int64(len(p)), s.size-off))]
	got := max(0, min(int64(len(want)), s.written-off))
	var err error
	switch {
	case got == 0:
	case s.extents == nil:
		copy(want, s.value[off:])
	case s.unit != 0:
		err = s.readUnits(want[:got], off)
	default:
		err = s.readClusters(want[:got], off)
	}
	if err != nil {
		return 0, err
	}
	clear(want[got:])
	if len(want) < len(p) {
		return len(want), io.EOF
	}
	return len(want), nil
}

// readClusters reads p at off as the clusters hold it.
func (s *stream) readClusters(p []byte, off int64) error {
	cb := s.f.clusterBytes
	i := sort.Search(len(s.extents), func(i int) bool {
		return s.extents[i].vcn+s.extents[i].n > uint64(off/cb)
	})
	for done := int64(0); done < int64(len(p)); i++ {
		if i >= len(s.extents) {
			return damaged("a stream's clusters end")
		}
		e := s.extents[i]
		in := off + done - int64(e.vcn)*cb
		left := e.n - uint64(in/cb) // in clusters, so that no hole overflows
		n := int64(len(p)) - done
		if left <= uint64(n/cb)+1 {
			n = min(n, int64(left)*cb-in%cb)
		}
		part := p[done : done+n]
		if e.lcn == hole {
			clear(part)
		} else if err := readAt(s.f.r, part, e.lcn*cb+in); err != nil {
			return err
		}
		done += n
	}
	return nil
}

func readAt(r io.ReaderAt, p []byte, off int64) error {
	n, err := r.ReadAt(p, off)
	if err == io.EOF && n == len(p) {
		return nil
	}
	return err
}

// readUnits reads p at off of a compressed stream.
func (s *stream) readUnits(p []byte, off int64) error {
	unitBytes := int64(s.unit) * s.f.clusterBytes
	for done := int64(0); done < int64(len(p)); {
		at := off + done
		in := at % unitBytes
		part := p[done:min(int64(len(p)), done+unitBytes-in)]
		first := uint64(at/unitBytes) * s.unit
		var err error
		if have := s.stored(first); have == s.unit || have == 0 { // plain, or a hole
			err = s.readClusters(part, at)
		} else {
			err = s.readPacked(part, first, have, in)
		}
		if err != nil {
			return err
		}
		done += int64(len(part))
	}
	return nil
}

// readPacked copies p from in bytes into the unit at cluster first, which
// is packed into have clusters.
func (s *stream) readPacked(p []byte, first, have uint64, in int64) error {
	s.unpackMu.Lock()
	defer s.unpackMu.Unlock()
	if s.unpacked == nil || s.unitAt != first {
		packed := make([]byte, int64(have)*s.f.clusterBytes)
		if err := s.readClusters(packed, int64(first)*s.f.clusterBytes); err != nil {
			return err
		}
		unit := s.unpacked
		if s.unpacked = nil; unit == nil {
			unit = make([]byte, int64(s.unit)*s.f.clusterBytes)
		}
		if err := unpackLZNT1(unit, packed); err != nil {
			return err
		}
		s.unpacked, s.unitAt = unit, first
	}
	copy(p, s.unpacked[in:])
	return nil
}

// stored is how many clusters of the unit from vcn on are on the disk,
// before its first hole.
func (s *stream) stored(vcn uint64) uint64 {
	i := sort.Search(len(s.extents), func(i int) bool { return s.extents[i].vcn+s.extents[i].n > vcn })
	at := vcn
	for ; i < len(s.extents) && at < vcn+s.unit && s.extents[i].lcn != hole; i++ {
		at = s.extents[i].vcn + s.extents[i].n
	}
	return min(at-vcn, s.unit)
}
