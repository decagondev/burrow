package exfat

// sets.go - entry sets on the disk: made for a new name, put into free
// slots, changed in place, marked unused. A disk writes a sector whole or
// not at all, so a set's file and stream entries, all that later changes
// touch, are always put in one sector; one that another system laid across
// two is moved before it is changed. A new set's later sectors are written
// before the one with its file entry, and a dead one's after it, so a cut
// leaves no set half there.

import (
	"syscall"
	"time"
	"unicode/utf16"
)

const fixedBytes = 2 * entryBytes // the file and stream entries

// newSet is a file's or directory's entry set, empty yet, with its name.
func (f *FS) newSet(units []uint16, attr uint16, t time.Time) []byte {
	names := (len(units) + nameChars - 1) / nameChars
	set := make([]byte, (2+names)*entryBytes)
	set[0], set[feCount] = typeFile, byte(1+names)
	le.PutUint16(set[feAttr:], attr)
	ts, tens := packTime(t)
	le.PutUint32(set[feCreated:], ts)
	set[feCreated10], set[feCreatedTZ] = tens, tzUTC
	set[entryBytes], set[entryBytes+seFlags] = typeStream, flagAlloc
	f.setName(set, units)
	return set
}

// setName writes units into set's name entries, as many as it has.
func (f *FS) setName(set []byte, units []uint16) {
	stream := set[entryBytes:]
	stream[seNameLen] = byte(len(units))
	le.PutUint16(stream[seNameHash:], f.up.hash(units))
	for i := 0; i < len(units); i += nameChars {
		e := set[(2+i/nameChars)*entryBytes:][:entryBytes]
		clear(e)
		e[0] = typeName
		for k, c := range units[i:min(i+nameChars, len(units))] {
			le.PutUint16(e[2+2*k:], c)
		}
	}
}

// encode puts n's sizes, clusters and times into its set.
func (n *node) encode() {
	stream := n.set[entryBytes:]
	stream[seFlags] = flagAlloc
	if n.contig {
		stream[seFlags] |= flagNoFatChain
	}
	le.PutUint64(stream[seValid:], uint64(n.valid))
	le.PutUint32(stream[seFirst:], n.first)
	le.PutUint64(stream[seLength:], uint64(n.size))
	le.PutUint16(n.set[feAttr:], n.attr)
	ts, tens := packTime(n.mtime)
	le.PutUint32(n.set[feModified:], ts)
	n.set[feModified10], n.set[feModifiedTZ] = tens, tzUTC
	ts, _ = packTime(n.atime)
	le.PutUint32(n.set[feAccessed:], ts)
	n.set[feAccessedTZ] = tzUTC
	le.PutUint16(n.set[feChecksum:], setChecksum(n.set))
}

func (f *FS) perSector() int { return int(f.sectorBytes) / entryBytes }

// writeSet writes n's file and stream entries as n is now. The root has no
// set, and a removed file's is no longer its own.
func (f *FS) writeSet(n *node) error {
	if n.set == nil || n.gone {
		return nil
	}
	if n.slot%f.perSector() == f.perSector()-1 {
		return f.moveSet(n)
	}
	n.encode()
	return f.writeRuns(n.parent.runs, n.set[:fixedBytes], int64(n.slot)*entryBytes)
}

// moveSet writes n's set in new slots of its directory and frees the old.
func (f *FS) moveSet(n *node) error {
	old := n.slot
	if err := f.insert(n.parent, n); err == syscall.ENOSPC { // no room to be careful
		n.encode()
		return f.writeRuns(n.parent.runs, n.set[:fixedBytes], int64(n.slot)*entryBytes)
	} else if err != nil {
		return err
	}
	return f.wipe(n.parent, old, n.set)
}

// slotsFor finds free slots in d for need entries whose first two share a
// sector; ok is false when it would pass the directory's end.
func (f *FS) slotsFor(d *dirState, need int) (at int, ok bool) {
	free := 0
	for i, t := range d.types {
		if t&typeInUse != 0 {
			free = 0
			continue
		}
		if free == 0 && i%f.perSector() == f.perSector()-1 {
			continue
		}
		if free++; free == need {
			return i + 1 - need, true
		}
	}
	at = len(d.types) - free
	return at, false
}

// insert puts n's set into directory p, which grows when it is full, and
// sets n.slot. It does not add n to p's nodes.
func (f *FS) insert(p, n *node) error {
	d, err := f.load(p)
	if err != nil {
		return err
	}
	need := len(n.set) / entryBytes
	at, ok := f.slotsFor(d, need)
	if !ok {
		if err := f.growDir(p, d, at+need-len(d.types)); err != nil {
			return err
		}
	}
	// a slot skipped at the end must not end the directory any more
	for i := at - 1; i >= 0 && d.types[i] == typeEnd; i-- {
		if err := f.writeRuns(p.runs, []byte{typeUnused}, int64(i)*entryBytes); err != nil {
			return err
		}
		d.types[i] = typeUnused
	}
	if end := at + need; d.junk && end < len(d.types) && d.types[end] == typeEnd {
		if err := f.writeRuns(p.runs, make([]byte, entryBytes), int64(end)*entryBytes); err != nil {
			return err
		}
	}
	n.slot = at
	n.encode()
	first := min(len(n.set), (f.perSector()-at%f.perSector())*entryBytes) // what the first sector holds
	if err := f.writeRuns(p.runs, n.set[first:], int64(at)*entryBytes+int64(first)); err != nil {
		return err
	}
	if err := f.writeRuns(p.runs, n.set[:first], int64(at)*entryBytes); err != nil {
		return err
	}
	for i := 0; i < need; i++ {
		d.types[at+i] = n.set[i*entryBytes]
	}
	return nil
}

// growDir adds zeroed clusters to directory p for at least slots more.
func (f *FS) growDir(p *node, d *dirState, slots int) error {
	more := f.clustersFor(int64(slots) * entryBytes)
	size := p.size + int64(more)*f.clusterBytes
	if size > maxDirBytes {
		return syscall.ENOSPC
	}
	runs, err := f.alloc(p.runs, more)
	if err != nil {
		return err
	}
	if err := f.zeroRuns(runs, p.size, size); err != nil {
		return err
	}
	if err := f.adopt(p, runs); err != nil {
		return err
	}
	p.size, p.valid = size, size
	d.types = append(d.types, make([]byte, size/entryBytes-int64(len(d.types)))...)
	return f.writeSet(p)
}

// wipe marks the slots of set, from slot on in directory p, unused.
func (f *FS) wipe(p *node, slot int, set []byte) error {
	d, err := f.load(p)
	if err != nil {
		return err
	}
	dead := append([]byte(nil), set...)
	for i := 0; i < len(dead); i += entryBytes {
		dead[i] &^= typeInUse
		d.types[slot+i/entryBytes] = dead[i]
	}
	return f.writeRuns(p.runs, dead, int64(slot)*entryBytes)
}

func utf16Of(name string) []uint16 { return utf16.Encode([]rune(name)) }
