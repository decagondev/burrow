package i915

// gen7regs.go - Haswell's registers and bits, where they are not Gen9's
// (regs.go). Names and values are those of Linux's i915 (MIT licence:
// gt/intel_gt_regs.h, gt/intel_engine_regs.h, i915_reg.h), which follow
// Intel's Programmer's Reference Manual for Haswell.

const (
	barBytes7   = 4 << 20
	tableBase7  = 2 << 20
	entryBytes7 = 4
	entryShared = 2 << 1 // written back, through the cache the processor has too

	// A physical address's bits 32 to 39 stand in an entry's low ones.
	highShift     = 28
	entryHighBits = 0x7F0
	dirHighBits   = 0xFF0

	regThreadsAwake = 0x13805C // reads 0 in these bits once all is awake
	threadsMask     = 7
	regFIFO         = 0x120008 // how many register writes still fit
	fifoMask        = 0x7F
	fifoSpare       = 20 // kept free, as Linux does
	regUnits        = 0x911C
	unitsShift      = 16
	unitsMask       = 3
)

// Interrupts: the chip's, the other chip's (the PC's hub), the engines' and
// the power unit's each have a mask, what is pending, and what is let
// through.
const (
	regChipEnable = 0x4400C
	regHubEnable  = 0xC400C
	regGTMask     = 0x44014
	regGTPending  = 0x44018
	regGTEnable   = 0x4401C
	chipMaster    = 1 << 31
	irqBlitShift7 = 22
)

// irqBanks7 are the masks of all four; what is pending is 4 on, the enable
// 8.
var irqBanks7 = [...]uint32{0x44004, 0xC4004, regGTMask, 0x44024}

// Memory.
const (
	regFaultRender  = 0x4094
	regFaultBlitter = 0x4294
	faultGlobal7    = 1 << 11
	regArbiter      = 0x4090  // GAM_ECOCHK
	regEcoBits      = 0x14090 // GAC_ECO_BITS
	regStatusRender = 0x4080
	regStatusBlit   = 0x4280
)

// An engine's, from its base.
const (
	ringStart       = 0x38
	ringCtl         = 0x3C
	ringSleep       = 0x50 // PSMI_CTL
	ringSync        = 0xC0 // INSTPM
	ringDirValid    = 0x220
	ringDirBase     = 0x228
	sleepNoMessage  = 1 << 0
	syncFlush       = 1 << 5
	syncForgets     = 1 << 9
	syncOrder       = 1 << 7
	gfxOwnAddresses = 1 << 9
	dirAll          = ^uint32(0) // all 2 GiB of addresses
	baseVideo       = 0x12000
	baseEnhance     = 0x1A000
)

// settings7 are the render engine's: lost when it is reset, kept in a
// context once it is made.
var settings7 = []setting{
	{0xB038, 1 << 27},                         // no atomics in the L3: they do not work there
	{0xE49C, maskOn(1 << 6)},                  // the same
	{0xE184, maskOn(1 << 9)},                  // WaSampleCChickenBitEnable
	{0x7000, maskOff(1<<2 | 1<<0)},            // the depth buffer's faster way; WaDisable_RenderCache_OperationalFlush
	{0x229C, maskOn(1<<13 | 1<<11)},           // WaBCSVCSTlbInvalidationMode
	{0x7004, maskOn(1 << 6)},                  // WaDisable4x2SubspanOptimization
	{0x7008, maskField(1<<9|1<<7, 1<<9|0<<7)}, // pixels are dealt to the units 16 by 4
	{0x209C, maskOn(1 << 14)},                 // WaDisableAsyncFlipPerfMode
}

// changes7 are the whole chip's. The last three: an address's bits are
// never mixed (swizzled), which is what programs are told.
var changes7 = []change{
	{0x9030, 0, 1 << 11},               // WaCatErrorRejectionIssue
	{regArbiter, 0, 3<<3 | 1<<6},       // page tables are cached; WaSwitchSolVfFArbitrationPriority
	{regEcoBits, 0, 3 << 8},            // and read 64 bytes at a time
	{0x101000, 1 << 0, 0},              // TILECTL
	{0x45000, 1 << 13, 0},              // DISP_ARB_CTL
	{0x20A0, 1 << 15, 0},               // WaVSRefCountFullforceMissDisable
	{0x4030, 0xFFFF0000, 1 << 5 << 16}, // ARB_MODE, a masked one
}

// gen7Rest lets the chip sleep.
func gen7Rest(*GPU) []setting {
	return []setting{{0xA098, 1000 << 16}, {0xA09C, 40<<16 | 30}, {0xA0A0, 30}, {0xA0A8, 125000}, {0xA0AC, 25},
		{baseVideo + ringMaxIdle, idleCount}, {baseEnhance + ringMaxIdle, idleCount},
		{0xA0B0, 0}, {0xA0B4, 1000}, {0xA0B8, 50000}, {0xA0BC, 150000}, {0xA0C0, 64000},
		{0xA010, 50000}, {regRC6Control, 1<<31 | 1<<27 | 1<<18}}
}
