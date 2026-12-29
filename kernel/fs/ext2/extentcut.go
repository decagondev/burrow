package ext2

// extentcut.go - freeing the end of a file with extents (W57-S04), from the
// right: extents, the nodes left with nothing, and then the tree made
// shallower while what is left fits a level up. The part of Truncate and of
// removing a file that trunc.go and iwrite.go do for block pointers. Never
// frees a block still named by the tree it writes. Docs: ADR-0021.

// trimExtents frees in's blocks from index keep on (f.mu held).
func (f *FS) trimExtents(in *inode, keep uint64) error {
	t := newTree(f, in, 0)
	root, err := t.node(0)
	if err != nil {
		return err
	}
	freed, err := t.cut(root, keep)
	for err == nil && root.depth > 0 {
		if len(root.ents) == 0 {
			root.depth, root.dirty = 0, true
			break
		}
		var only *node
		if only, err = t.node(root.ents[0].blk); err != nil || len(root.ents) > 1 || len(only.ents) > root.max {
			break
		}
		root.extentNode, root.dirty = only.extentNode, true
		delete(t.nodes, only.blk)
		err = f.freeBlock(only.blk)
		freed++
	}
	if err != nil {
		return err
	}
	in.blocks512 -= min(in.blocks512, freed*uint64(f.sb.blockSize/512))
	return t.flushNodes()
}

// cut frees what is below n from the file's block keep on, and says how
// many disk blocks that was.
func (t *tree) cut(n *node, keep uint64) (freed uint64, err error) {
	for len(n.ents) > 0 {
		last := &n.ents[len(n.ents)-1]
		if n.depth > 0 {
			below, err := t.node(last.blk)
			if err == nil && below.depth != n.depth-1 {
				err = errDepth
			}
			if err != nil {
				return freed, err
			}
			some, err := t.cut(below, keep)
			freed += some
			if err != nil || len(below.ents) > 0 {
				return freed, err
			}
			if err := t.f.freeBlock(below.blk); err != nil {
				return freed, err
			}
			delete(t.nodes, below.blk)
			n.ents, n.dirty = n.ents[:len(n.ents)-1], true
			freed++
			continue
		}
		end := uint64(last.first) + uint64(last.n)
		if end <= keep {
			break
		}
		from := max(uint64(last.first), keep) - uint64(last.first)
		for i := uint32(from); i < last.n; i++ {
			if err := t.f.freeBlock(last.blk + i); err != nil {
				return freed, err
			}
		}
		freed += uint64(last.n) - from
		n.dirty = true
		if from > 0 {
			last.n = uint32(from)
			break
		}
		n.ents = n.ents[:len(n.ents)-1]
	}
	return freed, nil
}
