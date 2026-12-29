package ntfs

// record.go - file records and the attributes in them. A record, and an
// index block, carries a check in the last two bytes of every 512: the real
// bytes are kept in its header (the fixup), and a check that does not match
// is a write that was cut off. A file with many attributes keeps some in
// other records and names them in an attribute list. Never returns an
// attribute that points outside its record.

import (
	"fmt"
	"syscall"
	"unicode/utf16"
)

// record is one entry of the master file table.
type record struct {
	no    uint64
	flags uint16
	base  uint64 // the record this one extends, 0 for none
	attrs []attr
}

// attr is one attribute, or one piece of one.
type attr struct {
	kind  uint32
	name  string
	flags uint16
	value []byte // resident

	nonRes              bool
	startVCN, lastVCN   uint64
	runs                []byte
	unitShift           uint16
	size, initializedAt int64
}

func damaged(format string, a ...any) error {
	return fmt.Errorf("ntfs: "+format+": %w", append(a, syscall.EIO)...)
}

// fixup checks b, a record or index block that starts with magic, and puts
// its real bytes back.
func fixup(b []byte, magic string) error {
	if string(b[:4]) != magic {
		return damaged("%q where %q belongs", b[:4], magic)
	}
	at, n := int(le.Uint16(b[frUSAOffset:])), int(le.Uint16(b[frUSACount:]))
	if n != len(b)/fixupStride+1 || at+2*n > fixupStride-2 {
		return damaged("a fixup array of %d at %d", n, at)
	}
	check := le.Uint16(b[at:])
	for i := 1; i < n; i++ {
		end := b[i*fixupStride-2:]
		if le.Uint16(end) != check {
			return damaged("a record written in part")
		}
		copy(end[:2], b[at+2*i:])
	}
	return nil
}

// record reads the file record ref names; a reference with a sequence
// number must match the record's, else the file is another one now.
func (f *FS) record(ref uint64) (*record, error) {
	no, seq := ref&refMask, uint16(ref>>48)
	b := make([]byte, f.recordBytes)
	if no >= uint64(f.mft.size/f.recordBytes) {
		return nil, damaged("file record %d of %d", no, f.mft.size/f.recordBytes)
	}
	if err := f.mft.readFull(b, int64(no)*f.recordBytes); err != nil {
		return nil, err
	}
	r, err := parseRecord(b, no)
	if err != nil {
		return nil, err
	}
	if seq != 0 && seq != le.Uint16(b[frSequence:]) {
		return nil, damaged("file record %d is another file's now", no)
	}
	return r, nil
}

func parseRecord(b []byte, no uint64) (*record, error) {
	if err := fixup(b, "FILE"); err != nil {
		return nil, err
	}
	r := &record{no: no, flags: le.Uint16(b[frFlags:]), base: le.Uint64(b[frBase:]) & refMask}
	if r.flags&recInUse == 0 {
		return nil, damaged("file record %d is not in use", no)
	}
	at, end := int(le.Uint16(b[frAttrs:])), min(int64(le.Uint32(b[frUsed:])), int64(len(b)))
	for {
		if int64(at)+4 > end {
			return nil, damaged("file record %d has no end", no)
		}
		if le.Uint32(b[at:]) == typeEnd {
			return r, nil
		}
		if int64(at)+atResHeader > end {
			return nil, damaged("file record %d: an attribute past its end", no)
		}
		n := int64(le.Uint32(b[at+atLength:]))
		if n < atResHeader || int64(at)+n > end || n%8 != 0 {
			return nil, damaged("file record %d: an attribute of %d bytes", no, n)
		}
		a, ok := parseAttr(b[at : int64(at)+n])
		if !ok {
			return nil, damaged("file record %d: attribute %#x", no, a.kind)
		}
		r.attrs = append(r.attrs, a)
		at += int(n)
	}
}

func parseAttr(b []byte) (a attr, ok bool) {
	a = attr{kind: le.Uint32(b), flags: le.Uint16(b[atFlags:]), nonRes: b[atNonRes] != 0}
	nameAt, nameLen := int(le.Uint16(b[atNameOffset:])), 2*int(b[atNameLen])
	if nameAt+nameLen > len(b) {
		return a, false
	}
	a.name = decodeName(b[nameAt : nameAt+nameLen])
	if !a.nonRes {
		at, n := int64(le.Uint16(b[atValueOff:])), int64(le.Uint32(b[atValueLen:]))
		if at+n > int64(len(b)) {
			return a, false
		}
		a.value = b[at : at+n]
		return a, true
	}
	if len(b) < atNonHeader {
		return a, false
	}
	a.startVCN, a.lastVCN = le.Uint64(b[atStartVCN:]), le.Uint64(b[atLastVCN:])
	a.unitShift = le.Uint16(b[atUnitShift:])
	a.size, a.initializedAt = int64(le.Uint64(b[atSize:])), int64(le.Uint64(b[atInitSize:]))
	runsAt := int(le.Uint16(b[atRunsOffset:]))
	if runsAt > len(b) || a.size < 0 || a.initializedAt < 0 {
		return a, false
	}
	a.runs = b[runsAt:]
	return a, true
}

func decodeName(b []byte) string {
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = le.Uint16(b[2*i:])
	}
	return string(utf16.Decode(units))
}

// attrs are all of a file's attributes, those in other records too.
func (f *FS) attrs(r *record) ([]attr, error) {
	var list *stream
	for _, a := range r.attrs {
		if a.kind == typeAttrList {
			s, err := f.stream([]attr{a}, typeAttrList, "")
			if err != nil {
				return nil, err
			}
			list = s
		}
	}
	if list == nil {
		return r.attrs, nil
	}
	if list.size > maxListBytes {
		return nil, damaged("an attribute list of %d bytes", list.size)
	}
	b := make([]byte, list.size)
	if err := list.readFull(b, 0); err != nil {
		return nil, err
	}
	out := append([]attr(nil), r.attrs...)
	seen := map[uint64]bool{r.no: true}
	for len(b) >= alMin {
		n := int(le.Uint16(b[alLength:]))
		if n < alMin || n > len(b) {
			return nil, damaged("an attribute list's entry of %d bytes", n)
		}
		ref := le.Uint64(b[alRef:])
		b = b[n:]
		if seen[ref&refMask] {
			continue
		}
		seen[ref&refMask] = true
		more, err := f.record(ref)
		if err != nil {
			return nil, err
		}
		if more.base != r.no {
			return nil, damaged("record %d belongs to %d, not to %d", more.no, more.base, r.no)
		}
		out = append(out, more.attrs...)
	}
	return out, nil
}

// find is the first attribute of a kind, whatever its name.
func find(attrs []attr, kind uint32) *attr {
	for i := range attrs {
		if attrs[i].kind == kind {
			return &attrs[i]
		}
	}
	return nil
}
