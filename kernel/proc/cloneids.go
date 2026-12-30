package proc

// cloneids.go - CLONE_SETTLS and the thread ids clone(2) writes, for a new
// process (BUG-0303): glibc's fork asks for its number in the child's
// memory (CLONE_CHILD_SETTID), and until now only new threads got it. The
// parent's word is written before the child runs, the child's in the
// child's own memory. A bad address is ignored, as Linux does. Never holds
// a lock. Docs: docs/man/man2/clone.2.

import "encoding/binary"

// cloneIDs is what clone's callers ask to be written; the zero value (fork,
// vfork) asks for nothing.
type cloneIDs struct {
	flags, parentTID, childTID, tls uint64
}

// tellFork writes c's number where ids says: in the parent p's memory and
// in mem, the child's, each as that process names it.
func (ids cloneIDs) tellFork(p, c *Process, mem *Mem) {
	var word [4]byte
	if ids.flags&cloneParentSettid != 0 {
		binary.LittleEndian.PutUint32(word[:], uint32(p.out(c.PID)))
		p.mem.CopyOut(ids.parentTID, word[:])
	}
	if ids.flags&cloneChildSettid != 0 {
		binary.LittleEndian.PutUint32(word[:], uint32(c.out(c.PID)))
		mem.CopyOut(ids.childTID, word[:])
	}
}
