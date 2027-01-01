package i915

// parsertables.go - what parser.go lets a program's commands do on Haswell:
// the commands that need looking at and the registers they may name. Both
// lists are Linux's (i915_cmd_parser.c, MIT licence: gen7_common_cmds,
// gen7_render_cmds, hsw_render_cmds, gen7_render_regs, hsw_render_regs);
// commands that are in neither list are let through.

// Commands by their first word's upper bits: of the memory interface (MI)
// from 23, of the pipeline from 16.
const (
	miShift   = 23
	pipeShift = 16
)

// action is what becomes of a command.
type action int

const (
	pass      action = iota // whatever it says
	refuse                  // never
	registers               // if every register it names is in the list
)

// rule is for one command.
type rule struct {
	words  int    // how long it is, or 0:
	length uint32 // the bits that say
	do     action
	at     int // registers: where the first stands,
	step   int // and how far the next is; 0: there is one
	bits   []never
}

// never are bits that must not be set in word at; with when, only if one of
// those bits is.
type never struct {
	at         int
	bits, when uint32
}

var notGlobal = []never{{0, globalAddr, 0}}

// miRules are by cmd >> miShift.
var miRules = map[uint32]rule{
	0x00: {words: 1},                                        // MI_NOOP
	0x01: {words: 1},                                        // MI_SET_PREDICATE
	0x02: {words: 1, do: refuse},                            // MI_USER_INTERRUPT
	0x03: {words: 1, do: refuse},                            // MI_WAIT_FOR_EVENT
	0x04: {words: 1},                                        // MI_FLUSH
	0x05: {words: 1},                                        // MI_ARB_CHECK
	0x06: {words: 1},                                        // MI_RS_CONTROL
	0x07: {words: 1},                                        // MI_REPORT_HEAD
	0x08: {words: 1, do: refuse},                            // MI_ARB_ON_OFF
	0x09: {words: 1},                                        // MI_URB_ATOMIC_ALLOC
	0x0B: {words: 1},                                        // MI_SUSPEND_FLUSH
	0x0C: {words: 1},                                        // MI_PREDICATE
	0x0D: {words: 1},                                        // MI_TOPOLOGY_FILTER
	0x0E: {words: 1},                                        // MI_SET_APPID
	0x0F: {words: 1},                                        // MI_RS_CONTEXT
	0x12: {length: 0x3F, do: refuse},                        // MI_LOAD_SCAN_LINES_INCL
	0x13: {length: 0x3F, do: refuse},                        // MI_LOAD_SCAN_LINES_EXCL
	0x14: {length: 0xFF, do: refuse},                        // MI_DISPLAY_FLIP
	0x16: {length: 0xFF, do: refuse},                        // MI_SEMAPHORE_MBOX
	0x18: {length: 0xFF, do: refuse},                        // MI_SET_CONTEXT
	0x19: {length: 0xFF},                                    // MI_URB_CLEAR
	0x20: {length: 0x3F, bits: notGlobal},                   // MI_STORE_DWORD_IMM
	0x21: {length: 0xFF, do: refuse},                        // MI_STORE_DWORD_INDEX
	0x22: {length: 0xFF, do: registers, at: 1, step: 2},     // MI_LOAD_REGISTER_IMM
	0x23: {length: 0xFF, do: refuse},                        // MI_UPDATE_GTT
	0x24: {words: 3, do: registers, at: 1, bits: notGlobal}, // MI_STORE_REGISTER_MEM
	0x27: {length: 0x3FF, bits: notGlobal},                  // MI_CLFLUSH
	0x28: {length: 0x3F, bits: []never{{1, 1 << 0, 0}}},     // MI_REPORT_PERF_COUNT
	0x29: {words: 3, do: registers, at: 1, bits: notGlobal}, // MI_LOAD_REGISTER_MEM
	0x2A: {length: 0xFF, do: registers, at: 1, step: 1},     // MI_LOAD_REGISTER_REG
	0x2B: {length: 0xFF},                                    // MI_RS_STORE_DATA_IMM
	0x2C: {length: 0xFF},                                    // MI_LOAD_URB_MEM
	0x2D: {length: 0xFF},                                    // MI_STORE_URB_MEM
	0x31: {length: 0xFF, do: refuse},                        // MI_BATCH_BUFFER_START: what it leads to was not looked at
	0x36: {length: 0xFF, bits: notGlobal},                   // MI_CONDITIONAL_BATCH_BUFFER_END
}

const (
	pcAfter    = 3 << 14 // PIPE_CONTROL: what to write when it is done
	pcRegister = 1 << 23
	pcNotify   = 1 << 8
)

// pipeRules are by cmd >> pipeShift.
var pipeRules = map[uint32]rule{
	0x680B: {words: 1},                                                                                     // 3DSTATE_VF_STATISTICS
	0x6904: {words: 1},                                                                                     // PIPELINE_SELECT
	0x7000: {length: 0xFFFF, bits: []never{{2, 3 << 3, 0}}},                                                // MEDIA_VFE_STATE: no registers for its threads
	0x7104: {length: 0xFF},                                                                                 // GPGPU_OBJECT
	0x7105: {length: 0xFF},                                                                                 // GPGPU_WALKER
	0x7839: {length: 0x7FF},                                                                                // 3DSTATE_DX9_CONSTANTF_VS
	0x783A: {length: 0x7FF},                                                                                // 3DSTATE_DX9_CONSTANTF_PS
	0x7843: {length: 0x1FF},                                                                                // 3DSTATE_BINDING_TABLE_EDIT_VS
	0x7844: {length: 0x1FF},                                                                                // _GS
	0x7845: {length: 0x1FF},                                                                                // _HS
	0x7846: {length: 0x1FF},                                                                                // _DS
	0x7847: {length: 0x1FF},                                                                                // _PS
	0x7917: {length: 0x1FF},                                                                                // 3DSTATE_SO_DECL_LIST
	0x7A00: {length: 0xFF, bits: []never{{1, pcRegister | pcNotify, 0}, {1, pcGlobal | pcIndex, pcAfter}}}, // PIPE_CONTROL
}

// fixedBits are bits of a register that must be written as 0, and only
// with a value that stands in the command; 0: all are free.
type fixedBits uint32

// allowed7 are the registers.
var allowed7 = makeAllowed7()

func makeAllowed7() map[uint32]fixedBits {
	rs := map[uint32]fixedBits{}
	span := func(from, to uint32) {
		for r := from; r <= to; r += 4 {
			rs[r] = 0
		}
	}
	span(0x2290, 0x2294) // GPGPU_THREADS_DISPATCHED
	span(0x2300, 0x235C) // what went through each stage, and the time
	span(0x2400, 0x240C) // MI_PREDICATE_SRC0 and 1
	span(0x2600, 0x267C) // the command reader's own numbers
	for _, r := range []uint32{0x2420, 0x2430, 0x2434, 0x2438, 0x243C, 0x2440} {
		rs[r] = 0 // 3DPRIM_*: what a drawing takes from memory
	}
	span(0x2500, 0x2508)   // GPGPU_DISPATCHDIM*
	span(0x5200, 0x521C)   // SO_NUM_PRIMS_WRITTEN
	span(0x5240, 0x525C)   // SO_PRIM_STORAGE_NEEDED
	span(0x5280, 0x528C)   // SO_WRITE_OFFSET
	span(0x12358, 0x1235C) // the other engines' time
	span(0x22358, 0x2235C)
	rs[0xB010], rs[0xB020], rs[0xB024] = 0, 0, 0 // how the L3 is shared out
	rs[0xB038] = ^fixedBits(1 << 27)             // atomics in the L3: only whether
	rs[0xE49C] = ^fixedBits(1<<22 | 1<<6)        // the same
	return rs
}
