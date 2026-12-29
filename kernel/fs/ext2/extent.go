package ext2

// extent.go - a file's blocks as extents (W57-S01): runs of blocks that lie
// in a row, in a tree whose root is in the inode's 60 bytes and whose other
// nodes are blocks. A run may be allocated and not yet written; it reads as
// zeros, as a hole does. Every node is checked before it is used: its
// magic, its depth, its order, its sum where the volume has them, and that
// nothing points off the volume, so a damaged tree is an error and never a
// loop. extentwrite.go changes them. Docs: ADR-0021; Linux's fs/ext4/ext4_extents.h.

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

const (
	extentsFlag   = 0x80000 // EXT4_EXTENTS_FL
	extentMagic   = 0xF30A
	extentEntry   = 12 // the header, an index entry and an extent alike
	ehEntries     = 2
	ehMax         = 4
	ehDepth       = 6
	eeLen         = 4
	eeStartHi     = 6
	eeStartLo     = 8
	eiLeafLo      = 4
	eiLeafHi      = 8
	extentMaxLen  = 32768 // a longer one is unwritten, and that much shorter
	extentMaxDeep = 5
)

var errDepth = errors.New("an extent node of the wrong depth")

// extent is a leaf's entry, or an index's, whose blk is the node below.
type extent struct {
	first     uint32 // the file's block it starts at
	n         uint32 // blocks, 0 in an index
	blk       uint32
	unwritten bool
}

type extentNode struct {
	depth int // 0: a leaf
	ents  []extent
}

func (in *inode) hasExtents() bool { return in.flags&extentsFlag != 0 }

// parseExtents checks and decodes the node in b.
func (s *super) parseExtents(b []byte) (*extentNode, error) {
	n, depth := int(le.Uint16(b[ehEntries:])), int(le.Uint16(b[ehDepth:]))
	if le.Uint16(b) != extentMagic || depth > extentMaxDeep ||
		n > int(le.Uint16(b[ehMax:])) || int(le.Uint16(b[ehMax:])) > len(b)/extentEntry-1 {
		return nil, fmt.Errorf("a broken extent node")
	}
	node := &extentNode{depth: depth, ents: make([]extent, n)}
	next := uint64(0) // no entry may start before the one ahead of it ends
	for i := range node.ents {
		p := b[extentEntry*(i+1):]
		e := extent{first: le.Uint32(p)}
		hi := le.Uint16(p[eeStartHi:])
		if depth > 0 {
			e.blk, hi = le.Uint32(p[eiLeafLo:]), le.Uint16(p[eiLeafHi:])
			e.n = 1
		} else {
			e.blk, e.n = le.Uint32(p[eeStartLo:]), uint32(le.Uint16(p[eeLen:]))
			if e.n > extentMaxLen {
				e.n, e.unwritten = e.n-extentMaxLen, true
			}
		}
		if hi != 0 || e.n == 0 || uint64(e.first) < next || e.blk < s.firstDataBlock ||
			uint64(e.blk)+uint64(e.n) > uint64(s.blocks) || uint64(e.first)+uint64(e.n) > math.MaxUint32 {
			return nil, fmt.Errorf("a broken extent at block %d of the file", e.first)
		}
		next = uint64(e.first) + uint64(e.n)
		if depth > 0 {
			e.n = 0
		}
		node.ents[i] = e
	}
	return node, nil
}

// extentNode is the node in block blk (0: the root, in the inode), read and
// checked once.
func (m *blockMap) extentNode(blk uint32) (*extentNode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n, ok := m.nodes[blk]; ok {
		return n, nil
	}
	b := m.in.raw[:]
	if blk != 0 {
		b = make([]byte, m.f.sb.blockSize)
		if _, err := m.f.r.ReadAt(b, int64(blk)*m.f.sb.blockSize); err != nil {
			return nil, err
		}
	}
	n, err := m.f.sb.parseExtents(b)
	if err != nil {
		return nil, err
	}
	if blk != 0 && m.f.sb.hasCsum() { // the inode's sum covers the root
		end := extentEntry * (1 + int(le.Uint16(b[ehMax:])))
		if end+extentTailLength > len(b) || crc32c(m.in.seed, b[:end]) != le.Uint32(b[end:]) {
			return nil, errChecksum
		}
	}
	if m.nodes == nil {
		m.nodes = map[uint32]*extentNode{}
	}
	m.nodes[blk] = n
	return n, nil
}

// extentRun is where the file's block n is, and how many follow it in the
// same way: on the disk from blk on, or, with blk 0, as zeros.
func (m *blockMap) extentRun(n uint64) (blk uint32, run uint64, err error) {
	if n >= math.MaxUint32 {
		return 0, 1, nil
	}
	node, err := m.extentNode(0)
	limit := uint64(math.MaxUint32) // the first block past this node
	for ; err == nil; node, err = m.child(node, blk) {
		i := sort.Search(len(node.ents), func(i int) bool { return uint64(node.ents[i].first) > n })
		if i < len(node.ents) {
			limit = min(limit, uint64(node.ents[i].first))
		}
		if i == 0 {
			return 0, limit - n, nil
		}
		e := node.ents[i-1]
		if node.depth > 0 {
			blk = e.blk
			continue
		}
		in := n - uint64(e.first)
		switch {
		case in >= uint64(e.n):
			return 0, limit - n, nil
		case e.unwritten:
			return 0, uint64(e.n) - in, nil
		}
		return e.blk + uint32(in), uint64(e.n) - in, nil
	}
	return 0, 0, fmt.Errorf("inode %d: %w", m.in.ino, err)
}

// child is the node at blk, one level below up.
func (m *blockMap) child(up *extentNode, blk uint32) (*extentNode, error) {
	n, err := m.extentNode(blk)
	if err == nil && n.depth != up.depth-1 {
		return nil, errDepth
	}
	return n, err
}
