package i915

// settings.go - what the chip must be told before it works right: Intel's
// workarounds for Gen9's faults (the names are Intel's, the values Linux's
// intel_workarounds.c, MIT licence), what the memory attributes mean, and
// how its caches treat each kind of surface.

// setting is a register and its value.
type setting struct{ reg, v uint32 }

// change sets and clears bits of a register that is not masked.
type change struct{ reg, clear, set uint32 }

// chipChanges are the whole chip's, lost in a full reset.
func chipChanges(f Family, s Shape) []change {
	cs := []change{
		{regSliceSelect, sliceSelectMask, lowest(s.Slices)<<sliceShift | lowest(s.Subslices)<<subsliceShift}, // WaProgramMgsrForCorrectSliceSpecificMmioReads
		{0x4DDC, 0, 1<<31 | 1<<27}, // WaCompressedResourceSamplerPbeMediaNewHashMode
		{0x4090, 0, 1 << 25},       // WaDisableHDCInvalidation
		{0x940C, 0, 1 << 14},       // WaDisableGafsUnitClkGating
		{0x4AB0, 0, 1 << 18},       // WaInPlaceDecompressionHang
		{0x4080, 0, 0xF},           // pages of 64 KiB may be used
	}
	if f != coffeeLake {
		cs = append(cs, change{0x4090, 0, 1 << 8}) // WaDisableKillLogic
	}
	return cs
}

func lowest(mask uint32) uint32 {
	for i := range uint32(32) {
		if mask>>i&1 != 0 {
			return i
		}
	}
	return 0
}

// renderChanges are the render engine's, lost when it is reset.
var renderChanges = []change{
	{0xB004, 0, 1 << 7}, // WaEnableGapsTsvCreditFix
	{0xB11C, 0, 1 << 2}, // WaEnableLbsSlaRetryTimerDecrement
	{0xB008, 1 << 0, 0}, // no atomics in the L3: they can hang it for good
	{regL3Control4, l3CoherentAtomics, l3FlushCoherent}, // the same; WaOCLCoherentLineFlush
}

// renderSettings are its masked ones.
var renderSettings = []setting{
	{0x20D4, maskOn(1 << 2)},  // WaContextSwitchWithConcurrentTLBInvalidate
	{0x20E0, maskOn(1 << 14)}, // WaEnablePreemptionGranularityControlByUMD
}

// contextSettings are a render context's: loaded once, kept in its image.
func contextSettings(f Family) []setting {
	rs := []setting{
		{0x7014, maskOn(1 << 13)},                      // WaCompressedResourceSamplerPbeMediaNewHashMode
		{0xE194, maskOn(1<<8 | 1<<4 | 1<<2)},           // the same; WaEnableYV12BugFixInHalfSliceChicken7, WaEnableSamplerGPGPUPreemptionSupport
		{0xE4F0, maskOn(1<<15 | 1<<8)},                 // WaClearFlowControlGpgpuContextSave, WaDisablePartialInstShootdown
		{0x7004, maskOn(1<<6 | 1<<1)},                  // Wa4x4STCOptimizationDisable, WaDisablePartialResolveInVc
		{0xE188, maskOff(1 << 3)},                      // WaCcsTlbPrefetchDisable
		{0x7300, maskOn(1<<15 | 1<<5 | 1<<4)},          // WaForceContextSaveRestoreNonCoherent, WaForceEnableNonCoherent
		{0xE184, maskOn(1 << 1)},                       // WaDisableSamplerPowerBypassForSOPingPong
		{0xE180, maskOn(1 << 13)},                      // WaDisableSTUnitPowerOptimization
		{0x2580, maskField(1<<0|1<<2|1<<1, 1<<2|0<<1)}, // WaDisable3DMidCmdPreemption, WaDisableGPGPUMidCmdPreemption
	}
	if f != skylake {
		rs = append(rs, setting{0x7014, maskOn(1 << 8)}, // WaToEnableHwFixForPushConstHWBug
			setting{0xE100, maskOn(1 << 4)}) // WaDisableSbeCacheDispatchPortSharing
	}
	return rs
}

// allowed are registers a program's own batch may use on the render engine.
func allowed(f Family) []uint32 {
	rs := []uint32{
		0x2248, // WaVFEStateAfterPipeControlwithMediaStateClear
		0x2580, // WaEnablePreemptionGranularityControlByUMD
		0x7304, // WaAllowUMDToModifyHDCChicken1
	}
	switch f {
	case coffeeLake:
		return append(rs, 0x7014, 0x2348|allowReadOnly|allowFour) // and the counts of pixels drawn
	case kabyLake:
		return append(rs, 0xB118) // WaDisableLSQCROPERFforOCL
	}
	return append(rs, 0x7014, 0xB118)
}

// contextFixes are commands the render engine runs each time it loads a
// context (WaFlushCoherentL3CacheLinesAtContextSwitch,
// WaClearSlmSpaceAtContextSwitch and two fixes for the order of vertices).
// keep is a global address where a register's value waits meanwhile.
func contextFixes(keep uint32) []uint32 {
	out := []uint32{miStopping, miStoreReg | globalAddr, regL3Control4, keep, 0,
		miLoadRegs | 1, regL3Control4, 0x40400000 | l3FlushCoherent}
	out = append(out, pipe(pcStall|pcDataFlush, 0, 0)...)
	out = append(out, miLoadRegMem|globalAddr, regL3Control4, keep, 0)
	out = append(out, pipe(pcL3Flush|pcIndex|pcStall|pcWrite, scratchAt, 0)...)
	out = append(out, loadRegs([]setting{
		{0x7014, maskOff(1 << 12)}, // WaDisableGatherAtSetShaderCommonSlice
		{0x2088, maskOn(1 << 1)},
		{0x2090, maskOn(1 << 12)},
	})...)
	out = append(out, miStopping|stopYes)
	for len(out)%(lineBytes/4) != 0 {
		out = append(out, miNoop)
	}
	return out
}

// attributes is the PAT: what the three bits of a table entry mean. 0 and 4
// are written back through every cache, 3 is not cached.
func attributes() uint64 {
	const back, llc, all = 3, 1 << 2, 2 << 2
	return back | llc | (1|all)<<8 | back<<16 | 0<<24 | (back|all)<<32 | (back|all|1<<4)<<40 | (back|all|2<<4)<<48 | (back|all|3<<4)<<56
}

// The caching a program picks for each surface by index: 0 none, 1 what the
// page table says, 2 everything; the rest are as 1, but for 63, the L3's own
// writes. Mesa counts on these.
const (
	mocsNone, mocsTable, mocsAll, mocsL3 = 0, 1, 2, 63

	mocsNoneV  = 1 | 2<<2
	mocsTableV = 3 << 4
	mocsAllV   = 3 | 2<<2 | 3<<4
	mocsL3V    = 3 | 1<<2 | 3<<4
	l3None     = 1 << 4
	l3Back     = 3 << 4
)

func mocs(i int) (surface, l3 uint32) {
	switch i {
	case mocsNone:
		return mocsNoneV, l3None
	case mocsAll:
		return mocsAllV, l3Back
	case mocsL3:
		return mocsL3V, l3None
	}
	return mocsTableV, l3Back
}

// setCaching loads that into an engine and, for the render engine, the L3.
func (c *class) setCaching(r Regs) {
	for i := range mocsEntries {
		v, _ := mocs(i)
		r.W32(c.mocs+uint32(i)*4, v)
	}
	if !c.render {
		return
	}
	for i := 0; i < mocsEntries; i += 2 {
		_, lo := mocs(i)
		_, hi := mocs(i + 1)
		r.W32(regMocsL3+uint32(i)*2, hi<<16|lo)
	}
}
