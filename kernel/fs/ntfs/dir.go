package ntfs

// dir.go - directories: a B+ tree of names whose root lies in the file
// record and whose blocks lie in a stream. A directory is read whole at its
// first use, in the tree's order, and kept for the next lookup. The short
// 8.3 names beside long ones are left out, and so are the volume's own
// files ($MFT and its like). Names are matched exactly first, then through
// the volume's up-case table. A tree that leads back to itself ends at the
// block already seen.

import (
	"io/fs"
	"strings"
	"syscall"
	"unicode/utf16"
)

// dirent is one name in a directory.
type dirent struct {
	name  string
	ref   uint64
	flags uint32 // file attributes as the index has them
	tag   uint32 // a reparse point's kind
}

func (e *dirent) isLink() bool { return e.flags&faReparse != 0 && isLinkTag(e.tag) }

// dirState is a directory read into memory.
type dirState struct {
	ents   []*dirent
	exact  map[string]*dirent
	folded map[string]*dirent
}

const maxCached = 50_000 // names kept in memory over all directories

// readDir is the directory whose record is ref; f.mu held.
func (f *FS) readDir(ref uint64) (*dirState, error) {
	no := ref & refMask
	if d := f.dirs[no]; d != nil {
		return d, nil
	}
	r, err := f.record(ref)
	if err != nil {
		return nil, err
	}
	if r.flags&recDirectory == 0 {
		return nil, syscall.ENOTDIR
	}
	attrs, err := f.attrs(r)
	if err != nil {
		return nil, err
	}
	d, err := f.readIndex(attrs)
	if err != nil {
		return nil, err
	}
	if f.cached += len(d.ents); f.cached > maxCached {
		f.dirs, f.cached = map[uint64]*dirState{}, len(d.ents)
	}
	f.dirs[no] = d
	return d, nil
}

// index is one walk of a directory's tree.
type index struct {
	f          *FS
	blocks     *stream // nil: all of it is in the root
	blockBytes int64
	unitBytes  int64 // what a block's number counts in
	seen       map[uint64]bool
	d          *dirState
}

func (f *FS) readIndex(attrs []attr) (*dirState, error) {
	d := &dirState{exact: map[string]*dirent{}, folded: map[string]*dirent{}}
	root, err := f.stream(attrs, typeIndexRoot, indexName)
	if err != nil {
		return nil, err
	}
	if root == nil || root.value == nil || len(root.value) < irHeader+ibHeader-ibVCN {
		return nil, damaged("a directory without an index")
	}
	x := &index{f: f, blockBytes: int64(le.Uint32(root.value[irBlockBytes:])), seen: map[uint64]bool{}, d: d}
	if x.blocks, err = f.stream(attrs, typeIndexAlloc, indexName); err != nil {
		return nil, err
	}
	if x.blockBytes < fixupStride || x.blockBytes > maxRecordBytes || x.blockBytes%fixupStride != 0 {
		return nil, damaged("index blocks of %d bytes", x.blockBytes)
	}
	x.unitBytes = f.clusterBytes
	if x.blockBytes < f.clusterBytes {
		x.unitBytes = fixupStride
	}
	return d, x.node(root.value[irHeader:], 0)
}

// maxDepth: a tree of 2^48 names is not half as deep.
const maxDepth = 64

// node adds the names of a node and of those below it; b starts at the
// node's header.
func (x *index) node(b []byte, depth int) error {
	at, end := int64(le.Uint32(b[ihEntries:])), int64(le.Uint32(b[ihUsed:]))
	if end > int64(len(b)) || depth > maxDepth {
		return damaged("an index node of %d bytes", end)
	}
	for {
		if at+minIndexEntry > end {
			return damaged("an index node without an end")
		}
		e := b[at:end]
		n, flags := int64(le.Uint16(e[ieLength:])), le.Uint16(e[ieFlags:])
		if n < minIndexEntry || n > int64(len(e)) {
			return damaged("an index entry of %d bytes", n)
		}
		e = e[:n]
		if flags&entrySubnode != 0 && n >= minIndexEntry+8 {
			if err := x.block(le.Uint64(e[n-8:]), depth+1); err != nil {
				return err
			}
		}
		if flags&entryLast != 0 {
			return nil
		}
		key := int64(le.Uint16(e[ieKeyLength:]))
		if ieKey+key > n || !x.add(le.Uint64(e), e[ieKey:ieKey+key]) {
			return damaged("an index entry's name")
		}
		at += n
	}
}

func (x *index) block(vcn uint64, depth int) error {
	if x.seen[vcn] {
		return damaged("an index that leads back to itself")
	}
	x.seen[vcn] = true
	if x.blocks == nil || vcn > uint64(x.blocks.size/x.unitBytes) {
		return damaged("index block %d is not there", vcn)
	}
	b := make([]byte, x.blockBytes)
	if err := x.blocks.readFull(b, int64(vcn)*x.unitBytes); err != nil {
		return err
	}
	if err := fixup(b, "INDX"); err != nil {
		return err
	}
	if le.Uint64(b[ibVCN:]) != vcn {
		return damaged("index block %d says it is %d", vcn, le.Uint64(b[ibVCN:]))
	}
	return x.node(b[ibHeader:], depth)
}

// add takes one FILE_NAME.
func (x *index) add(ref uint64, key []byte) bool {
	if len(key) < fnName || fnName+2*int(key[fnNameLen]) > len(key) {
		return false
	}
	if key[fnNamespace] == spaceDOS || ref&refMask < firstUserRec {
		return true
	}
	e := &dirent{name: decodeName(key[fnName:][:2*int(key[fnNameLen])]), ref: ref,
		flags: le.Uint32(key[fnFlags:]), tag: le.Uint32(key[fnReparse:])}
	if e.name == "." || !fs.ValidPath(e.name) || strings.Contains(e.name, "/") || x.d.exact[e.name] != nil {
		return true // no name io/fs has a way to ask for
	}
	if e.flags&faReparse != 0 && e.tag <= maxEABytes { // that place holds the size of WSL's attributes instead
		if m, err := x.f.meta(ref); err == nil {
			e.tag = m.tag
		}
	}
	x.d.ents = append(x.d.ents, e)
	x.d.exact[e.name] = e
	if k := x.f.fold(e.name); x.d.folded[k] == nil {
		x.d.folded[k] = e
	}
	return true
}

func (d *dirState) lookup(f *FS, name string) *dirent {
	if e := d.exact[name]; e != nil {
		return e
	}
	return d.folded[f.fold(name)]
}

// fold is name in the volume's upper case.
func (f *FS) fold(name string) string {
	units := utf16.Encode([]rune(name))
	b := make([]byte, 0, 2*len(units))
	for _, c := range units {
		b = le.AppendUint16(b, f.upcase[c])
	}
	return string(b)
}
