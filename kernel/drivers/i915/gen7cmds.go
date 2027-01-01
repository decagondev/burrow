package i915

// gen7cmds.go - the commands this driver writes into Haswell's rings, in
// the order Linux's gen6_engine_cs.c and intel_ring_submission.c have them
// (MIT licence): addresses are one word, and the chip wants more stops
// between things than Gen9 does.

const (
	miArbiter    = 0x08 << 23 // MI_ARB_ON_OFF: may the engine look elsewhere? bit 0: yes
	miSetContext = 0x18 << 23
	miStoreIndex = 0x21<<23 | 1
	miStore7     = miStore // the second word is not used
	miStoreReg7  = 0x24<<23 | 1
	miBatch7     = 0x31 << 23
	batchBound   = 1 << 13 // no privilege

	contextGlobal  = 1 << 8 // the image's address is a global one
	contextSave    = 1 << 3 // the resource streamer's state too
	contextRestore = 1 << 2
	contextNoLoad  = 1 << 0

	pipeControl7   = 3<<29 | 3<<27 | 2<<24 | 2
	pcScoreboard   = 1 << 1
	pcMediaClear   = 1 << 16
	pcFlushAll     = pcTargetFlush | pcDepthFlush | pcDataFlush | pcFlush
	pcForgetAll    = pcTLB | pcCodeInval | pcTextureInval | pcVertexInval | pcConstInval | pcStateInval | pcMediaClear
	pcNumber       = pcStall | pcWrite | pcGlobal
	flushScratchAt = 0x80 * 4 // in an engine's status page
	blitNumbers    = 32       // how often the copy engine says its number: once may come after the interrupt
)

func pipe7(flags, at, v uint32) []uint32 { return []uint32{pipeControl7, flags, at, v} }

func loadReg(reg, v uint32) []uint32 { return []uint32{miLoadRegs | 1, reg, v} }

// before makes what the processor wrote visible to the work that follows,
// and has the engine forget every address.
func (r *ring7) before() []uint32 {
	if !r.e.class.render {
		return []uint32{miFlush | flushTLB | flushStore | flushIndex, flushScratchAt | flushGlobal, 0, miNoop}
	}
	return append(pipe7(pcStall|pcScoreboard, 0, 0), pipe7(pcNumber|pcForgetAll, r.scratch.at, 0)...)
}

// after makes the work's results visible, writes seq and interrupts.
func (r *ring7) after(seq uint32) []uint32 {
	if r.e.class.render {
		return append(pipe7(pcNumber|pcFlushAll, r.e.status.at+statusSeqAt, seq), miUserIRQ, miNoop)
	}
	out := []uint32{miFlush | flushTLB | flushStore | flushIndex, statusSeqAt | flushGlobal, seq}
	for range blitNumbers {
		out = append(out, miStoreIndex, statusSeqAt, seq)
	}
	return append(out, miFlush, 0, 0, miUserIRQ, miNoop)
}

// swap has the render engine save the context it has and load c's.
func (r *ring7) swap(c *Context) [][]uint32 {
	base := r.e.class.base
	flush := pipe7(pcNumber|pcFlushAll, r.scratch.at, 0)
	tables := append(loadReg(base+ringDirValid, dirAll), loadReg(base+ringDirBase, r.dir)...)
	tables = append(tables, miStoreReg7|globalAddr, base+ringDirBase, r.scratch.at) // it waits for the load
	tables = append(tables, loadReg(base+ringSync, maskOn(syncForgets))...)

	flags := uint32(contextGlobal | contextSave | contextRestore)
	if c.fresh {
		flags = contextGlobal | contextSave | contextNoLoad
	}
	// The other engines must not fall asleep meanwhile, nor this one turn
	// to other work (WaProgramMiArbOnOffAroundMiSetContext).
	others := [...]uint32{baseBlitter + ringSleep, baseVideo + ringSleep, baseEnhance + ringSleep}
	each := func(v uint32) []uint32 {
		out := []uint32{miLoadRegs | uint32(2*len(others)-1)}
		for _, reg := range others {
			out = append(out, reg, v)
		}
		return out
	}
	load := append([]uint32{miArbiter}, each(maskOn(sleepNoMessage))...)
	load = append(load, miNoop, miSetContext, c.image.at|flags, miNoop)
	load = append(load, each(maskOff(sleepNoMessage))...)
	load = append(load, miStoreReg7|globalAddr, others[len(others)-1], r.scratch.at, miNoop, miArbiter|stopYes)
	return [][]uint32{flush, tables, flush, r.before(), load}
}

// batch runs those at va, and comes back.
func (*ring7) batch(va uint64, trusted bool) []uint32 {
	if trusted {
		return []uint32{miBatch7, uint32(va)}
	}
	return []uint32{miBatch7 | batchOwn | batchBound, uint32(va)}
}
