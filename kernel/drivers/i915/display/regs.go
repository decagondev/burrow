package display

// regs.go - the registers, by Linux's names (i915_reg.h and display/*_regs.h).

const enable = 1 << 31

// A pipe's registers are pipeStep apart, and so are a timing's; the laptop
// panel's own timing is at panelStep.
const (
	pipeStep   = 0x1000
	panelStep  = 0xF000
	panelTrans = 3
	pipeCount  = 3
)

// The timings (TRANS_HTOTAL_A and on): each less one, start low, end high.
const (
	regHTotal  = 0x60000
	regHSync   = 0x60008
	regVTotal  = 0x6000C
	regVSync   = 0x60014
	regSource  = 0x6001C // PIPEASRC, by pipe
	regFunc    = 0x60400 // TRANS_DDI_FUNC_CTL_A
	regConf    = 0x70008 // TRANSACONF
	confRuns   = 1 << 30 // TRANSCONF_STATE_ENABLE
	confLaced  = 3 << 21 // TRANSCONF_INTERLACE_MASK_HSW
	timingMask = 0x1FFF

	funcPortShift  = 28
	funcPortMask   = 7
	funcModeShift  = 24
	funcModeMask   = 7
	funcHigh       = 1 << 16 // TRANS_DDI_PHSYNC
	funcVHigh      = 1 << 17
	funcInputShift = 12 // the panel's timing: which pipe feeds it
	funcInputMask  = 7
)

// What a pipe is at.
const (
	regLine   = 0x70000 // PIPEADSL
	lineMask  = 0x1FFF
	regFrames = 0x70040 // PIPEA_FRMCOUNT_G4X
)

// The plane (DSPACNTR on Haswell, PLANE_CTL_1_A on Gen9, at one place).
const (
	regPlane     = 0x70180
	regStride    = 0x70188
	regSize      = 0x70190 // PLANE_SIZE, Gen9
	regSurface   = 0x7019C
	regOffset    = 0x701A4 // DSPAOFFSET, PLANE_OFFSET
	regLive      = 0x701AC // what is being shown
	surfaceMask  = 0xFFFFF000
	strideUnit   = 64  // Gen9's, without tiles
	strideTiled  = 512 // and with
	formatMask7  = 15 << 26
	formatBGRX7  = 6 << 26 // DISP_FORMAT_BGRX888
	tiled7       = 1 << 10
	rotated7     = 1 << 15
	formatMask9  = 15<<24 | 1<<20 // and RGBX order
	formatXRGB9  = 4 << 24
	tiledMask9   = 7 << 10
	tiledX9      = 1 << 10
	alphaMask9   = 3 << 4
	packed9      = 1 << 15 // a compressed picture
	rotatedMask9 = 3
)

// The cursor.
const (
	regCursor     = 0x70080 // CURACNTR
	regCursorAt   = 0x70084 // CURABASE: writing it makes the rest count
	regCursorPos  = 0x70088
	cursor64      = 0x27 // MCURSOR_MODE_64_ARGB_AX
	cursorSignX   = 1 << 15
	cursorSignY   = 1 << 31
	regMarks      = 0x45100 // WM0_PIPEA_ILK; pipe C's is at 0x45200
	regMarksC     = 0x45200
	cursorMark    = 6 // lines of memory kept ready: a 64-pixel cursor's need
	cursorMarkMax = 0xFF
	regCompress   = 0x43208 // ILK_DPFC_CONTROL
)

// regsDeepMarks are WM1_LP_ILK to WM3_LP_ILK.
var regsDeepMarks = []uint32{0x45108, 0x4510C, 0x45110}

// The power of everything but pipe A and the panel's timing.
const (
	regPowerOurs = 0x45404 // HSW_PWR_WELL_CTL2, the driver's request
	powerAsk     = 1 << 31
	powerOn      = 1 << 30
)

// trans is register off of timing t.
func trans(off uint32, t int) uint32 {
	if t == panelTrans {
		return off + panelStep
	}
	return off + uint32(t)*pipeStep
}

func ofPipe(off uint32, n int) uint32 { return off + uint32(n)*pipeStep }
