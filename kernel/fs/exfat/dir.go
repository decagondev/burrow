package exfat

// dir.go - directories in memory: each file and directory is a node, with
// its entry set as it is on the disk, and a directory read once keeps its
// nodes, so a lookup reads nothing. The kernel is the volume's only writer,
// so what is here is what is there. When too many nodes are loaded, the
// directories with nothing open under them are let go (evict). A set whose
// checksum or shape is wrong is never shown, never written over, and keeps
// its directory from being removed: fsck.exfat decides about it.

import (
	"io/fs"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
)

// maxLoaded is how many nodes stay in memory (about 300 bytes each).
const maxLoaded = 50_000

type node struct {
	fs     *FS
	id     uint64 // its name in the page cache
	parent *node
	name   string
	key    string // the name folded
	slot   int    // its file entry's index in the parent
	set    []byte // its entry set as on the disk; nil for the root
	attr   uint16
	first  uint32
	size   int64
	valid  int64 // bytes written; the rest of size reads as zeros
	contig bool  // one run, with no FAT chain
	mtime  time.Time
	atime  time.Time
	runs   []run
	mapped bool // runs holds the clusters
	opens  int  // handles on it: it stays in memory, and its clusters its own
	gone   bool // removed: no name; the last handle frees its clusters
	dir    *dirState
}

// dirState is a directory read into memory.
type dirState struct {
	types []byte // the type of every slot; past the end marker all typeEnd
	junk  bool   // the disk has something else past the end marker
	ents  []*node
	byKey map[string]*node
	odd   int // damaged or unnameable sets
}

func (n *node) isDir() bool { return n.attr&attrDirectory != 0 }

func pathErr(op, name string, err error) error { return &fs.PathError{Op: op, Path: name, Err: err} }

// mapRuns finds n's clusters once.
func (f *FS) mapRuns(n *node) (err error) {
	if n.mapped || n.set == nil {
		return nil
	}
	want := f.clustersFor(n.size)
	if n.contig || want == 0 {
		n.runs, err = f.oneRun(n.first, want)
	} else {
		n.runs, err = f.chain(n.first, want)
	}
	n.mapped = err == nil
	return err
}

// readDirData is a directory's every byte.
func (f *FS) readDirData(n *node) ([]byte, error) {
	if n.size > maxDirBytes {
		return nil, syscall.EIO
	}
	if err := f.mapRuns(n); err != nil {
		return nil, err
	}
	return f.readWhole(n.runs, n.size)
}

// load reads directory n if it is not in memory.
func (f *FS) load(n *node) (*dirState, error) {
	if n.dir != nil {
		return n.dir, nil
	}
	raw, err := f.readDirData(n)
	if err != nil {
		return nil, err
	}
	slots := len(raw) / entryBytes
	d := &dirState{types: make([]byte, slots), byKey: map[string]*node{}}
	for i := 0; i < slots; {
		e := raw[i*entryBytes:]
		if e[0] == typeEnd {
			for j := i; j < slots; j++ {
				d.junk = d.junk || raw[j*entryBytes] != typeEnd
			}
			break
		}
		size := 1
		if e[0] == typeFile {
			if c := f.parseSet(e); c != nil {
				c.parent, c.slot = n, i
				size = len(c.set) / entryBytes
				if d.byKey[c.key] == nil && listable(c.name) {
					d.add(c)
					f.loaded++
				} else {
					d.odd++
				}
			} else {
				d.odd++
			}
		}
		for j := i; j < i+size; j++ {
			d.types[j] = raw[j*entryBytes]
		}
		i += size
	}
	n.dir = d
	return d, nil
}

func (d *dirState) add(c *node) {
	d.ents = append(d.ents, c)
	d.byKey[c.key] = c
}

func (d *dirState) drop(c *node) {
	delete(d.byKey, c.key)
	for i, e := range d.ents {
		if e == c {
			d.ents = append(append([]*node(nil), d.ents[:i]...), d.ents[i+1:]...)
			return
		}
	}
}

// parseSet decodes the entry set that raw starts with, or nil when it is
// not a whole one: its count, its checksum, its stream entry and its name.
func (f *FS) parseSet(raw []byte) *node {
	count := int(raw[feCount]) + 1
	if count < 3 || len(raw) < count*entryBytes {
		return nil
	}
	set := append([]byte(nil), raw[:count*entryBytes]...)
	stream := set[entryBytes:]
	if setChecksum(set) != le.Uint16(set[feChecksum:]) || stream[0] != typeStream {
		return nil
	}
	left := int(stream[seNameLen])
	units := make([]uint16, 0, left)
	for i := 2; i < count && left > 0; i++ {
		e := set[i*entryBytes:]
		if e[0] != typeName {
			return nil
		}
		for k := 0; k < nameChars && left > 0; k++ {
			units = append(units, le.Uint16(e[2+2*k:]))
			left--
		}
	}
	if left > 0 || len(units) == 0 {
		return nil
	}
	f.nextID++
	n := &node{fs: f, id: f.nextID, set: set, name: string(utf16.Decode(units)), attr: le.Uint16(set[feAttr:]),
		first: le.Uint32(stream[seFirst:]), size: int64(le.Uint64(stream[seLength:])), valid: int64(le.Uint64(stream[seValid:])),
		contig: stream[seFlags]&flagNoFatChain != 0,
		mtime:  unpackTime(le.Uint32(set[feModified:]), set[feModified10], set[feModifiedTZ]),
		atime:  unpackTime(le.Uint32(set[feAccessed:]), 0, set[feAccessedTZ])}
	n.key = f.up.key(n.name)
	if n.size < 0 || n.valid < 0 || n.valid > n.size || n.size > int64(f.clusters)*f.clusterBytes {
		return nil
	}
	return n
}

// lookup walks name (an io/fs path) from the root.
func (f *FS) lookup(name string) (*node, error) {
	if !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	if f.loaded > maxLoaded {
		f.evict(f.root)
	}
	cur := f.root
	if name == "." {
		return cur, nil
	}
	for _, part := range strings.Split(name, "/") {
		if !cur.isDir() {
			return nil, syscall.ENOTDIR
		}
		d, err := f.load(cur)
		if err != nil {
			return nil, err
		}
		if cur = d.byKey[f.up.key(part)]; cur == nil {
			return nil, fs.ErrNotExist
		}
	}
	return cur, nil
}

// evict lets go of every directory below n (n too) that has nothing open in
// it, and says whether it could let go of n's.
func (f *FS) evict(n *node) bool {
	if n.dir == nil {
		return true
	}
	free := true
	for _, c := range n.dir.ents {
		if !f.evict(c) || c.opens > 0 {
			free = false
		}
	}
	if free {
		f.loaded -= len(n.dir.ents)
		n.dir = nil
	}
	return free
}
