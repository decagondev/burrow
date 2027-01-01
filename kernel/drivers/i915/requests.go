package i915

// requests.go - the requests Mesa's iris makes of the chip (Linux's
// drm/i915_drm.h, laid out by hand; gem.go, contexts.go, execbuffer.go and
// params.go answer). What iris does not ask for on a Gen9 chip is not
// there: views of a tiled buffer through the aperture, reading and writing
// buffers by request, performance counters, and the copy engine, whose work
// Linux must read word by word before it runs.

import "burrow/kernel/drm"

// Request numbers, from 0x40.
const (
	reqGetparam       = 0x46
	reqBusy           = 0x57
	reqCreate         = 0x5B
	reqSetDomain      = 0x5F
	reqSetTiling      = 0x61
	reqGetTiling      = 0x62
	reqGetAperture    = 0x63
	reqMapOffset      = 0x64
	reqMadvise        = 0x66
	reqExecbuffer     = 0x69
	reqWait           = 0x6C
	reqContextCreate  = 0x6D
	reqContextDestroy = 0x6E
	reqSetCaching     = 0x6F
	reqGetCaching     = 0x70
	reqReadRegister   = 0x71
	reqResetStats     = 0x72
	reqUserMemory     = 0x73
	reqContextGet     = 0x74
	reqContextSet     = 0x75
	reqQuery          = 0x79
	reqSpaceCreate    = 0x7A
	reqSpaceDestroy   = 0x7B
)

type getparam struct {
	Param int32
	_     uint32
	Value uint64
}

type gemCreate struct {
	Size        uint64
	Handle, Pad uint32
}

type gemMapOffset struct {
	Handle, Pad       uint32
	Offset            uint64
	Flags, Extensions uint64
}

type gemSetDomain struct{ Handle, Read, Write uint32 }

type gemTiling struct{ Handle, Mode, Stride, Swizzle uint32 }

type gemGetTiling struct{ Handle, Mode, Swizzle, PhysSwizzle uint32 }

type gemAperture struct{ Size, Available uint64 }

type gemMadvise struct{ Handle, Advice, Retained uint32 }

type gemCaching struct{ Handle, Caching uint32 }

type gemBusy struct{ Handle, Busy uint32 }

type gemWait struct {
	Handle, Flags uint32
	Timeout       int64 // ns; below 0: for ever
}

type gemUserMemory struct {
	At, Size      uint64
	Flags, Handle uint32
}

type contextCreate struct {
	ID, Flags  uint32
	Extensions uint64
}

type contextDestroy struct{ ID, Pad uint32 }

type contextParam struct {
	ID, Size uint32
	Param    uint64
	Value    uint64
}

type extension struct {
	Next        uint64
	Name, Flags uint32
	Reserved    [4]uint32
}

type spaceControl struct {
	Extensions uint64
	Flags, ID  uint32
}

type resetStats struct{ ID, Flags, Resets, Guilty, Pending, Pad uint32 }

type readRegister struct{ Offset, Value uint64 }

type query struct {
	Count, Flags uint32
	Items        uint64
}

type queryItem struct {
	ID     uint64
	Length int32
	Flags  uint32
	Data   uint64
}

type execbuffer struct {
	Objects              uint64
	Count, Start, Length uint32
	DR1, DR4             uint32
	CountFences          uint32
	Fences               uint64
	Flags                uint64
	Context              uint64
	FenceFD              uint64 // in the low half, out the high
}

type execObject struct {
	Handle, Relocations uint32
	RelocationsAt       uint64
	Alignment, At       uint64
	Flags               uint64
	Padded, Reserved    uint64
}

type execFence struct{ Handle, Flags uint32 }

var commands = map[uint8]drm.Call{
	reqGetparam:       drm.On(drm.Render, in((*session).getparam)),
	reqBusy:           drm.On(drm.Render, busy),
	reqCreate:         drm.On(drm.Render, in((*session).create)),
	reqSetDomain:      drm.On(drm.Render, setDomain),
	reqSetTiling:      drm.On(drm.Render, setTiling),
	reqGetTiling:      drm.On(drm.Render, getTiling),
	reqGetAperture:    drm.On(drm.Render, in((*session).aperture)),
	reqMapOffset:      drm.On(drm.Render, mapOffset),
	reqMadvise:        drm.On(drm.Render, madvise),
	reqExecbuffer:     drm.On(drm.Render, in((*session).execbuffer)),
	reqWait:           drm.On(drm.Render, waitFor),
	reqContextCreate:  drm.On(drm.Render, in((*session).contextCreate)),
	reqContextDestroy: drm.On(drm.Render, in((*session).contextDestroy)),
	reqSetCaching:     drm.On(drm.Render, setCaching),
	reqGetCaching:     drm.On(drm.Render, getCaching),
	reqReadRegister:   drm.On(drm.Render, in((*session).readRegister)),
	reqResetStats:     drm.On(drm.Render, in((*session).resetStats)),
	reqUserMemory:     drm.On(drm.Render, in((*session).userMemory)),
	reqContextGet:     drm.On(drm.Render, in((*session).contextGet)),
	reqContextSet:     drm.On(drm.Render, in((*session).contextSet)),
	reqQuery:          drm.On(drm.Render, in((*session).query)),
	reqSpaceCreate:    drm.On(drm.Render, in((*session).spaceCreate)),
	reqSpaceDestroy:   drm.On(drm.Render, in((*session).spaceDestroy)),
}

// Commands makes g a drm.Commander.
func (g *GPU) Commands() map[uint8]drm.Call { return commands }
