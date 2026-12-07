package ext2

// dirindex.go - an index in memory of each big directory (W45-S03): its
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
	"io/fs"
	"sync"
)

var errBrokenEntry = errors.New("ext2: a broken directory entry")

// Directories smaller than this many blocks are scanned as before: cheap,
// and most directories are small.
const indexMinBlocks = 4

// At most this many directories are indexed at once; past it one is
// dropped (and built again if it is used again).
const indexMaxDirs = 256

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
}

// dirIndexes are a volume's indexes; mu guards the map, not an index:
// an index changes only under FS.mu's write lock, when no reader runs.
type dirIndexes struct {
	mu   sync.Mutex
	dirs map[uint32]*dirIndex
}

// indexOf is dir's index, built now if need be; nil for a small directory.
func (f *FS) indexOf(dir *inode) (*dirIndex, error) {
	blocks := dir.size / f.sb.blockSize
	if blocks < indexMinBlocks {
		return nil, nil
	}
	f.dirIdx.mu.Lock()
	defer f.dirIdx.mu.Unlock()
	if x := f.dirIdx.dirs[dir.ino]; x != nil && int64(len(x.room)) == blocks {
		return x, nil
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
	if f.dirIdx.dirs == nil {
		f.dirIdx.dirs = map[uint32]*dirIndex{}
	}
	if len(f.dirIdx.dirs) >= indexMaxDirs {
		for ino := range f.dirIdx.dirs { // any one
			delete(f.dirIdx.dirs, ino)
			break
		}
	}
	f.dirIdx.dirs[dir.ino] = x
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

// add records name -> in in block i of x's directory (x may be nil).
func (x *dirIndex) add(f *FS, name string, in *inode, i int64) {
	if x == nil {
		return
	}
	typ := uint8(0)
	if f.hasType {
		typ = ftOf(in)
	}
	x.names[name] = idxEnt{ino: in.ino, typ: typ, blk: int32(i)}
}

// dropIndex forgets directory ino's index (its inode is freed).
func (f *FS) dropIndex(ino uint32) {
	f.dirIdx.mu.Lock()
	delete(f.dirIdx.dirs, ino)
	f.dirIdx.mu.Unlock()
}

// lookup is name's entry in dir through its index; ok is false when dir
// has none (a small directory: scan it).
func (f *FS) lookup(dir *inode, name string) (idxEnt, bool, error) {
	x, err := f.indexOf(dir)
	if err != nil || x == nil {
		return idxEnt{}, false, err
	}
	e, found := x.names[name]
	if !found {
		return idxEnt{}, true, fs.ErrNotExist
	}
	return e, true, nil
}
