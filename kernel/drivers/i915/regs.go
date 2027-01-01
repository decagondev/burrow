package i915

// regs.go - the registers this driver touches, by their offsets in BAR 0,
// and their bits. Names and values are those of Linux's i915 (MIT licence,
// drivers/gpu/drm/i915/gt/intel_gt_regs.h, intel_engine_regs.h and
// i915_reg.h), which follow Intel's Programmer's Reference Manuals for
// Skylake and Kaby Lake. A "masked" register's high half says which bits of
// its low half a write changes.

// Regs is the chip's BAR 0: registers in its first half, the global
// address table in its second.
type Regs interface {
	R32(off uint32) uint32
	W32(off, v uint32)
	W64(off uint32, v uint64)
}

const (
	barBytes  = 16 << 20
	tableBase = 8 << 20 // the global address table in BAR 0
)

// Waking the chip: one request and one answer for each power well.
const (
	regWakeRender    = 0xA278
	regWakeMedia     = 0xA270
	regWakeGT        = 0xA188
	regAwakeRender   = 0x0D84
	regAwakeMedia    = 0x0D88
	regAwakeGT       = 0x130044
	wakeKernel       = 1 << 0
	regRC6Control    = 0xA090
	regRC6State      = 0xA094
	regPowerGate     = 0xA210
	regReset         = 0x941C
	resetEverything  = 1 << 0
	resetRender      = 1 << 1
	resetBlitter     = 1 << 3
	regFuse2         = 0x9120
	regEUDisable     = 0x9134 // and +4 for each slice
	fuseSliceShift   = 25
	fuseSliceMask    = 7
	fuseSubsliceOff  = 20
	fuseSubsliceMask = 0xF
)

// Interrupts.
const (
	regMasterIRQ   = 0x44200
	masterEnable   = 1 << 31
	masterRender   = 1 << 0
	masterBlitter  = 1 << 1
	regGTIRQ       = 0x44300 // a bank; + 0x10 for each of four
	gtBanks        = 4
	bankMask       = 0x4 // in a bank: 1 keeps an interrupt back
	bankPending    = 0x8 // written back to clear
	bankEnable     = 0xC
	irqUser        = 1 << 0 // MI_USER_INTERRUPT
	irqError       = 1 << 3
	irqSwitch      = 1 << 8 // the engine took or finished a context
	irqRenderShift = 0
	irqBlitShift   = 16
)

// Memory.
const (
	regPATLow         = 0x40E0
	regPATHigh        = 0x40E4
	regTableFlush     = 0x101008
	tableFlush        = 1 << 0
	regForgetRender   = 0x4260 // write 1, and it reads 0 when done
	regForgetBlitter  = 0x426C
	regFault          = 0x4094
	faultValid        = 1 << 0
	regFaultAddr      = 0x4B10
	regFaultAddrHigh  = 0x4B14
	faultHighBits     = 0xF
	faultGlobal       = 1 << 4
	regTLBEntries     = 0x4DD4
	tlbEntriesGen9    = 0x67F1427F
	regTableCache     = 0x4024
	regMocsRender     = 0xC800 // one register for each index
	regMocsBlitter    = 0xCC00
	regMocsL3         = 0xB020 // two indexes in each register
	mocsEntries       = 64
	regSliceSelect    = 0x0FDC
	sliceSelectMask   = 0xF << 24
	sliceShift        = 26
	subsliceShift     = 24
	regL3Control4     = 0xB118
	l3FlushCoherent   = 1 << 21
	l3CoherentAtomics = 1 << 22
)

// An engine's registers, from its base.
const (
	baseRender  = 0x02000
	baseBlitter = 0x22000

	ringHead        = 0x34
	ringTail        = 0x30
	ringInstr       = 0x68 // the command being carried out
	ringActive      = 0x74 // and where
	ringActiveHigh  = 0x5C
	ringStatusPage  = 0x80
	ringStatusMask  = 0x98
	ringMaxIdle     = 0x54 // how long without work is idle, for the chip's sleep
	ringMode        = 0x9C
	ringIRQMask     = 0xA8 // its interrupts, where they stand in the chip's bank
	ringErrors      = 0xB0
	ringErrorMask   = 0xB4
	ringResetCtl    = 0xD0
	ringSubmit      = 0x230
	ringGfxMode     = 0x29C
	ringStatusPtr   = 0x3A0
	ringAllow       = 0x4D0 // registers a program may write; 12 of them
	ringAllowed     = 12
	headMask        = 0x1FFFFC
	modeStop        = 1 << 8
	modeIdle        = 1 << 9
	gfxRunLists     = 1 << 15
	resetRequest    = 1 << 0
	resetReady      = 1 << 1
	resetCatError   = 1 << 2
	errInstruction  = 1 << 0
	allowReadOnly   = 1 << 28
	allowFour       = 1 << 0
	statusEntries   = 6
	statusEventsAt  = 0x10 * 4 // in the status page
	statusWriteAt   = 0x1F * 4
	statusSeqAt     = 0x30 * 4
	eventIdleActive = 1 << 0
	eventPreempted  = 1 << 1
	eventSwitch     = 1 << 2
	eventActiveIdle = 1 << 3
	eventComplete   = 1 << 4
)

// Time, as the engines write it into programs' buffers.
const (
	regTime         = 0x2358 // the render engine's count; its high half is next
	regTimeSource   = 0xA26C
	timeDivided     = 1 << 0
	timeShift       = 1
	timeShiftMask   = 3
	regTimeDivider  = 0x44074
	timeWholeMask   = 0x3FF
	timeFracShift   = 12
	timeFracMask    = 0xF
	timeCrystal     = 24_000_000
	timeShiftLength = 3
)

// The clock and the chip's rest.
const (
	regClockCaps    = 0x145998 // the speeds there are
	regClockAsk     = 0xA008
	regClockVideo   = 0xA00C
	regClockLimits  = 0xA014
	regClockNow     = 0xA01C
	regClockControl = 0xA024
	regClockUpAt    = 0xA02C
	regClockDownAt  = 0xA030
	regClockUpEI    = 0xA068
	regClockDownEI  = 0xA06C
	regClockIdle    = 0xA070
	regClockMask    = 0xA168
	clockShift      = 23
	clockLowShift   = 14
	clockOn         = 1<<11 | 2<<9 | 1<<8 | 1<<7 | 2<<3 | 2 // the speed asked for, by the whole chip
	regRestPlace    = 0xD48                                 // where the chip keeps its state asleep
	regRestTime     = 0x138108                              // how long it has slept, 1.28 us each
)

// displayBanks are the interrupts of the three pipes, the ports, the rest of
// the display and the power unit: none of them this driver's yet.
var displayBanks = [...]uint32{0x44400, 0x44410, 0x44420, 0x44440, 0x44460, 0x444E0}

func maskOn(bits uint32) uint32  { return bits<<16 | bits }
func maskOff(bits uint32) uint32 { return bits << 16 }

// maskField writes v into the field mask.
func maskField(mask, v uint32) uint32 { return mask<<16 | v }
