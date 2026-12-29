package ext2

// extentwrite.go - a file's extents changed (W57-S04): a block is added to
// the tree by growing the extent beside it, or by a new entry, for which a
// full node is split and a full root pushed one level down; a block set
// aside and never written becomes written, its extent parted around it;
// cutting a file's end frees blocks and nodes from the right, and pulls the
// last ones back into the inode. Nodes change in memory until flush. A
// failed allocation leaves a whole tree. Never leaves an empty node.
// Docs: ADR-0021; extent.go reads them; Linux's fs/ext4/extents.c.

import (
	"math"
	"slices"
	"sort"
	"syscall"
)

const (
	rootExtents      = nPointers*4/extentEntry - 1
	extentMaxUnwrite = extentMaxLen - 1
)

// node is an extent node being changed.
type node struct {
	extentNode
	blk   uint32 // 0: the root, in the inode
	max   int
	dirty bool
}

// at is one step of the way to a block: a node, and the entry taken, the
// last that starts at or before the block; -1 when none does.
type at struct {
	n *node
	i int
}

// setRoot puts n in the inode's 60 bytes.
func (in *inode) setRoot(n *extentNode) {
	clear(in.raw[:])
	putNode(in.raw[:], n, rootExtents)
	for i := range in.ptr {
		in.ptr[i] = le.Uint32(in.raw[4*i:])
	}
}

// startExtents makes a new inode's block map an empty tree of extents.
func (f *FS) startExtents(in *inode) {
	if f.sb.incompat&incompatExtents != 0 {
		in.flags |= extentsFlag
		in.setRoot(&extentNode{})
	}
}

func putNode(b []byte, n *extentNode, max int) {
	le.PutUint16(b, extentMagic)
	le.PutUint16(b[ehEntries:], uint16(len(n.ents)))
	le.PutUint16(b[ehMax:], uint16(max))
	le.PutUint16(b[ehDepth:], uint16(n.depth))
	for i, e := range n.ents {
		p := b[extentEntry*(i+1):]
		le.PutUint32(p, e.first)
		if n.depth > 0 {
			le.PutUint32(p[eiLeafLo:], e.blk)
			continue
		}
		size := e.n
		if e.unwritten {
			size += extentMaxLen
		}
		le.PutUint16(p[eeLen:], uint16(size))
		le.PutUint32(p[eeStartLo:], e.blk)
	}
}

// node is the node in block blk (0: the root), as changed so far.
func (t *tree) node(blk uint32) (*node, error) {
	if n, ok := t.nodes[blk]; ok {
		return n, nil
	}
	read, err := newBlockMap(t.f, t.in).extentNode(blk)
	if err != nil {
		return nil, err
	}
	n := &node{extentNode: extentNode{read.depth, slices.Clone(read.ents)}, blk: blk, max: rootExtents}
	if blk != 0 {
		n.max = int(t.f.sb.blockSize)/extentEntry - 1
	}
	t.keep(n)
	return n, nil
}

func (t *tree) keep(n *node) {
	if t.nodes == nil {
		t.nodes = map[uint32]*node{}
	}
	t.nodes[n.blk] = n
}

// way is the path from the root to the leaf where the file's block b is or
// belongs.
func (t *tree) way(b uint32) ([]at, error) {
	n, err := t.node(0)
	var out []at
	for err == nil {
		i := sort.Search(len(n.ents), func(i int) bool { return n.ents[i].first > b }) - 1
		if n.depth > 0 {
			i = max(i, 0)
		}
		out = append(out, at{n, i})
		if n.depth == 0 {
			return out, nil
		}
		below := n.depth - 1
		if n, err = t.node(n.ents[i].blk); err == nil && n.depth != below {
			err = errDepth
		}
	}
	return nil, err
}

// roomFor is way to a leaf that has room for more entries.
func (t *tree) roomFor(b uint32, more int) ([]at, error) {
	for {
		w, err := t.way(b)
		if err != nil {
			return nil, err
		}
		l := len(w) - 1
		if len(w[l].n.ents)+more <= w[l].n.max {
			return w, nil
		}
		for l > 0 && len(w[l-1].n.ents) == w[l-1].n.max { // the highest full one first
			l--
		}
		if err := t.split(w, l); err != nil {
			return nil, err
		}
	}
}

// split moves the upper half of w's node l to a new one, or, when the way
// goes past its last entry, that entry alone: a file written in order fills
// its nodes. The root's entries all move, one level down.
func (t *tree) split(w []at, l int) error {
	n := w[l].n
	blk, err := t.alloc()
	if err != nil {
		return err
	}
	from := len(n.ents) / 2
	switch {
	case l == 0:
		from = 0
	case w[l].i == len(n.ents)-1:
		from = len(n.ents) - 1
	}
	fresh := &node{extentNode: extentNode{n.depth, slices.Clone(n.ents[from:])}, blk: blk,
		max: int(t.f.sb.blockSize)/extentEntry - 1, dirty: true}
	t.keep(fresh)
	n.ents, n.dirty = n.ents[:from], true
	up := extent{first: fresh.ents[0].first, blk: blk}
	if l == 0 {
		n.depth++
		n.ents = append(n.ents, up)
		return nil
	}
	parent := w[l-1]
	parent.n.ents, parent.n.dirty = slices.Insert(parent.n.ents, parent.i+1, up), true
	return nil
}

// extentBlock is ensure for a file with extents.
func (t *tree) extentBlock(b uint64) (blk uint32, isNew bool, err error) {
	if b >= math.MaxUint32 {
		return 0, false, syscall.EFBIG
	}
	n := uint32(b)
	w, err := t.way(n)
	if err != nil {
		return 0, false, err
	}
	leaf, i := w[len(w)-1].n, w[len(w)-1].i
	if i >= 0 {
		e := leaf.ents[i]
		in := n - e.first
		if in < e.n && !e.unwritten {
			return e.blk + in, false, nil
		}
		if in < e.n {
			return e.blk + in, true, t.setWritten(n)
		}
		if goal := uint64(e.blk) + uint64(in); goal < uint64(t.f.sb.blocks) {
			t.goal = uint32(goal) // where it would join, or leave room for what lies between
		}
	}
	if blk, err = t.alloc(); err != nil {
		return 0, false, err
	}
	e := extent{first: n, n: 1, blk: blk}
	if i >= 0 && joins(leaf.ents[i], e) {
		leaf.ents[i].n++
		leaf.dirty = true
		leaf.join(i)
		return blk, true, nil
	}
	if w, err = t.roomFor(n, 1); err != nil {
		t.giveBack(blk)
		return 0, false, err
	}
	t.put(w, w[len(w)-1].i+1, 0, e)
	return blk, true, nil
}

// setWritten parts the unwritten extent that has the file's block n.
func (t *tree) setWritten(n uint32) error {
	w, err := t.roomFor(n, 2)
	if err != nil {
		return err
	}
	i := w[len(w)-1].i
	e := w[len(w)-1].n.ents[i]
	in := n - e.first
	var parts []extent
	if in > 0 {
		parts = append(parts, extent{e.first, in, e.blk, true})
	}
	parts = append(parts, extent{n, 1, e.blk + in, false})
	if in+1 < e.n {
		parts = append(parts, extent{n + 1, e.n - in - 1, e.blk + in + 1, true})
	}
	t.put(w, i, 1, parts...)
	return nil
}

// put replaces old entries of w's leaf from i on by es.
func (t *tree) put(w []at, i, old int, es ...extent) {
	leaf := w[len(w)-1].n
	leaf.ents, leaf.dirty = slices.Replace(leaf.ents, i, i+old, es...), true
	first := leaf.ents[0].first
	for l := len(w) - 2; l >= 0; l-- { // an index entry never starts after what is below it
		if e := &w[l].n.ents[w[l].i]; first < e.first {
			e.first, w[l].n.dirty = first, true
		}
	}
	for k := i + len(es) - 1; k >= max(i-1, 0); k-- {
		leaf.join(k)
	}
}

// joins says whether b goes on where a ends, in the file and on the disk.
func joins(a, b extent) bool {
	limit := uint32(extentMaxLen)
	if a.unwritten {
		limit = extentMaxUnwrite
	}
	return a.unwritten == b.unwritten && a.first+a.n == b.first && a.blk+a.n == b.blk && a.n+b.n <= limit
}

// join makes entry i and the next one, where they can be.
func (n *node) join(i int) {
	if i+1 < len(n.ents) && joins(n.ents[i], n.ents[i+1]) {
		n.ents[i].n += n.ents[i+1].n
		n.ents = slices.Delete(n.ents, i+1, i+2)
	}
}

// flushNodes writes the changed nodes; the root goes into the inode.
func (t *tree) flushNodes() error {
	for blk, n := range t.nodes {
		if !n.dirty {
			continue
		}
		n.dirty = false
		if blk == 0 {
			t.in.setRoot(&n.extentNode)
			continue
		}
		b := make([]byte, t.f.sb.blockSize)
		putNode(b, &n.extentNode, n.max)
		if t.f.sb.hasCsum() {
			end := extentEntry * (1 + n.max)
			le.PutUint32(b[end:], crc32c(t.in.seed, b[:end]))
		}
		if err := t.f.putBlock(b, blk); err != nil {
			return err
		}
	}
	return nil
}
