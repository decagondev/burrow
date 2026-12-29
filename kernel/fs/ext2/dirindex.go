package ext2

// dirindex.go - an index in memory of each directory in use (W45-S03; only
// big ones before BUG-0263, when a walk read and decoded every small
// directory on its way again, 12 of them per layer in a container): its
// names, with the block each lives in, and each block's largest free gap.
// A plain ext2 directory is a list, so a lookup read and decoded all of it
// and a create read every block again for room: the n-th file in one
// directory cost n entries (OpenJDK's LotsOfSyntheticClasses, tens of
// thousands of class files, timed out). With the index a lookup is a map
// read and a create reads the one block it writes. The index is built at a
// directory's first use and kept exact by addEntry, growDir and
// removeEntry, the only writers of directory blocks once a directory has
// entries; freeing the directory's inode drops it. The disk stays plain
// ext2 (htree indexes on disk are E31's). Never trusts a stale index: a
// block count that differs from the inode's rebuilds it.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S03).

import (
	"errors"
	"fmt"
	"io/fs"
	"sync"
)

var errBrokenEntry = errors.New("ext2: a broken directory entry")

// At most this many directories, and this many directory blocks (beyond the
// newest directory's), are indexed at once; past either some are dropped
// (and built again if they are used again).
const (
	indexMaxDirs   = 4096
	indexMaxBlocks = 16384
)

// idxEnt is a name's entry: its inode, type and directory block.
type idxEnt struct {
	ino uint32
	typ uint8
	blk int32
}

// dirIndex is one directory's index.
type dirIndex struct {
	names map[string]idxEnt
	room  []int // per block: the largest entry it has room for, in bytes
	built int   // len(room) when it was put in dirIndexes
}

// dirIndexes are a volume's indexes; mu guards the map, not an index:
// an index changes only under FS.mu's write lock, when no reader runs.
type dirIndexes struct {
	mu     sync.Mutex
	dirs   map[uint32]*dirIndex
	blocks int // in all of dirs, as each was built
}

func (d *dirIndexes) get(ino uint32) *dirIndex {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dirs[ino]
}

func (d *dirIndexes) put(ino uint32, x *dirIndex) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dirs == nil {
		d.dirs = map[uint32]*dirIndex{}
	}
	d.dropLocked(ino)
	for old := range d.dirs { // any ones
		if len(d.dirs) < indexMaxDirs && d.blocks <= indexMaxBlocks {
			break
		}
		d.dropLocked(old)
	}
	x.built = len(x.room)
	d.blocks += x.built
	d.dirs[ino] = x
}

func (d *dirIndexes) dropLocked(ino uint32) {
	if x := d.dirs[ino]; x != nil {
		d.blocks -= x.built
		delete(d.dirs, ino)
	}
}

// indexOf is dir's index, built now if need be. f.mu is held: two readers
// may build the same one, and either is right.
func (f *FS) indexOf(dir *inode) (*dirIndex, error) {
	blocks := dir.size / f.sb.blockSize
	if x := f.dirIdx.get(dir.ino); x != nil && int64(len(x.room)) == blocks {
		return x, nil
	}
	if err := f.plausibleDir(dir); err != nil {
		return nil, err
	}
	x := &dirIndex{names: map[string]idxEnt{}, room: make([]int, blocks)}
	for i := int64(0); i < blocks; i++ {
		b, _, err := f.dirBlock(dir, i)
		if err != nil {
			return nil, err
		}
		room, err := f.indexBlock(x, b, int32(i))
		if err != nil {
			return nil, err
		}
		x.room[i] = room
	}
	f.dirIdx.put(dir.ino, x)
	return x, nil
}

// indexBlock adds block i's names to x and says how big an entry fits in it.
func (f *FS) indexBlock(x *dirIndex, b []byte, i int32) (int, error) {
	room := 0
	for off := 0; off+deName <= len(b); {
		rec := int(le.Uint16(b[off+deRecLen:]))
		nl := f.nameLenAt(b[off:])
		if rec < deName || rec%4 != 0 || off+rec > len(b) || deName+nl > rec {
			return 0, errBrokenEntry
		}
		used := 0
		if ino := le.Uint32(b[off+deInode:]); ino != 0 {
			used = recLen(nl)
			name := string(b[off+deName : off+deName+nl])
			if name != "." && name != ".." {
				typ := uint8(0)
				if f.hasType {
					typ = b[off+deFileType]
				}
				x.names[name] = idxEnt{ino: ino, typ: typ, blk: i}
			}
		}
		room = max(room, rec-used)
		off += rec
	}
	return room, nil
}

// blockRoom is how big an entry fits in directory block b.
func (f *FS) blockRoom(b []byte) int {
	room := 0
	for off := 0; off+deName <= len(b); {
		rec := int(le.Uint16(b[off+deRecLen:]))
		if rec < deName || off+rec > len(b) {
			return 0
		}
		used := 0
		if le.Uint32(b[off+deInode:]) != 0 {
			used = recLen(f.nameLenAt(b[off:]))
		}
		room = max(room, rec-used)
		off += rec
	}
	return room
}

// add records name -> in in block i of x's directory.
func (x *dirIndex) add(f *FS, name string, in *inode, i int64) {
	typ := uint8(0)
	if f.hasType {
		typ = ftOf(in)
	}
	x.names[name] = idxEnt{ino: in.ino, typ: typ, blk: int32(i)}
}

// dropIndex forgets directory ino's index (its inode is freed).
func (f *FS) dropIndex(ino uint32) {
	f.dirIdx.mu.Lock()
	f.dirIdx.dropLocked(ino)
	f.dirIdx.mu.Unlock()
}

// lookup is name's entry in dir through its index.
func (f *FS) lookup(dir *inode, name string) (idxEnt, error) {
	x, err := f.indexOf(dir)
	if err != nil {
		return idxEnt{}, fmt.Errorf("inode %d: %w", dir.ino, err)
	}
	e, found := x.names[name]
	if !found {
		return idxEnt{}, fs.ErrNotExist
	}
	return e, nil
}
