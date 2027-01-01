package i915

// commands.go - the commands this driver writes into rings and batches, as
// Linux's intel_gpu_commands.h encodes them (MIT licence), and the pieces of
// a request made of them.

const (
	miNoop       = 0
	miUserIRQ    = 0x02 << 23
	miCheck      = 0x05 << 23 // a place to stop for another context
	miStopping   = 0x08 << 23 // may the engine stop here? bit 0: yes
	miBatchEnd   = 0x0A << 23
	miStore      = 0x20<<23 | 2 // a dword to an address
	miLoadRegs   = 0x22 << 23
	miStoreReg   = 0x24<<23 | 2
	miFlush      = 0x26<<23 | 1
	miLoadRegMem = 0x29<<23 | 2
	miBatch      = 0x31<<23 | 1

	stopYes        = 1 << 0
	globalAddr     = 1 << 22 // miStore, miStoreReg, miLoadRegMem
	batchOwn       = 1 << 8  // miBatch: the context's addresses, no privilege
	flushStore     = 1 << 14
	flushTLB       = 1 << 18
	flushIndex     = 1 << 21 // the address is in the context's status page
	flushGlobal    = 1 << 2  // in the address
	loadPosted     = 1 << 12
	pipeControl    = 3<<29 | 3<<27 | 2<<24 | 4
	pipeWords      = 6
	pcDepthFlush   = 1 << 0
	pcStateInval   = 1 << 2
	pcConstInval   = 1 << 3
	pcVertexInval  = 1 << 4
	pcDataFlush    = 1 << 5
	pcFlush        = 1 << 7
	pcTextureInval = 1 << 10
	pcCodeInval    = 1 << 11
	pcTargetFlush  = 1 << 12
	pcWrite        = 1 << 14
	pcTLB          = 1 << 18
	pcStall        = 1 << 20
	pcIndex        = 1 << 21
	pcGlobal       = 1 << 24
	pcL3Flush      = 1 << 27

	// scratchAt is a place in a context's own status page (its image's
	// first page) that flushes write to and nobody reads.
	scratchAt = 0x34 * 4
)

// loadRegs sets registers.
func loadRegs(rs []setting) []uint32 {
	if len(rs) == 0 {
		return nil
	}
	out := []uint32{miLoadRegs | uint32(2*len(rs)-1)}
	for _, r := range rs {
		out = append(out, r.reg, r.v)
	}
	return append(out, miNoop)
}

func pipe(flags, at, v uint32) []uint32 { return []uint32{pipeControl, flags, at, 0, v, 0} }

// before makes what the processor wrote visible to the work that follows.
func (c *class) before() []uint32 {
	if !c.render {
		return []uint32{miFlush + 1 | flushIndex | flushStore | flushTLB, scratchAt, 0, 0}
	}
	const all = pcStall | pcTLB | pcCodeInval | pcTextureInval | pcVertexInval | pcConstInval | pcStateInval | pcWrite | pcIndex
	// a vertex cache is only emptied after an empty one of these, on Gen9
	return append(pipe(0, 0, 0), pipe(all, scratchAt, 0)...)
}

// batch runs the commands at va, and comes back.
func batch(va uint64) []uint32 {
	return []uint32{miStopping | stopYes, miBatch | batchOwn, uint32(va), uint32(va >> 32), miStopping, miNoop}
}

// after makes the work's results visible, then writes seq to the global
// address at, then interrupts.
func (c *class) after(at, seq uint32) []uint32 {
	var out []uint32
	if c.render {
		out = append(pipe(pcStall|pcTLB|pcTargetFlush|pcDepthFlush|pcDataFlush, 0, 0),
			pipe(pcFlush|pcStall|pcWrite|pcGlobal, at, seq)...)
	} else {
		out = []uint32{miFlush + 1 | flushStore, at | flushGlobal, 0, seq}
	}
	return append(out, miUserIRQ, miStopping|stopYes, miCheck, miNoop)
}

// storeWord32 and jumpTo are for the batches of test.go.
func storeWord32(va uint64, v uint32) []uint32 {
	return []uint32{miStore, uint32(va), uint32(va >> 32), v}
}

func jumpTo(va uint64) []uint32 { return []uint32{miBatch | batchOwn, uint32(va), uint32(va >> 32)} }
