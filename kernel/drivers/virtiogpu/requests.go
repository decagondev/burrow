package virtiogpu

// requests.go - the requests Mesa's virgl driver makes of the card
// (Linux's drm/virtgpu_drm.h, laid out by hand; render.go answers). Blob
// resources and contexts of other kinds are not there, and GETPARAM says so.

import "burrow/kernel/drm"

// Request numbers, from 0x40.
const (
	reqMap            = 0x41
	reqExecbuffer     = 0x42
	reqGetparam       = 0x43
	reqResourceCreate = 0x44
	reqResourceInfo   = 0x45
	reqTransferFrom   = 0x46
	reqTransferTo     = 0x47
	reqWait           = 0x48
	reqGetCaps        = 0x49
)

const (
	param3D      = 1
	paramCapsFix = 2
	paramCapsets = 7
	paramsKnown  = 9
	waitNowait   = 1
	execFenceIn  = 1
	execFenceOut = 2
	execFlags    = execFenceIn | execFenceOut
	syncobjReset = 1
)

type mapReq struct {
	Offset      uint64
	Handle, Pad uint32
}

type execbuffer struct {
	Flags, Size   uint32
	Command, Bos  uint64
	CountBos      uint32
	FenceFD       int32
	Ring          uint32
	SyncobjStride uint32
	CountIn       uint32
	CountOut      uint32
	In, Out       uint64
}

type execSyncobj struct {
	Handle, Flags uint32
	Point         uint64
}

type getparam struct{ Param, Value uint64 }

type resourceCreate struct {
	Target, Format, Bind, Width, Height, Depth uint32
	ArraySize, LastLevel, Samples, Flags       uint32
	Bo, Resource, Size, Stride                 uint32
}

type resourceInfo struct{ Bo, Resource, Size, BlobMem uint32 }

type box struct{ X, Y, Z, W, H, D uint32 }

type transfer struct {
	Bo                                 uint32
	Box                                box
	Level, Offset, Stride, LayerStride uint32
}

type waitReq struct{ Handle, Flags uint32 }

type getCaps struct {
	ID, Version uint32
	Addr        uint64
	Size, Pad   uint32
}

var commands = map[uint8]drm.Call{
	reqMap:            drm.On(drm.Render, mapBuffer),
	reqExecbuffer:     drm.On(drm.Render, in3D((*session).execbuffer)),
	reqGetparam:       drm.On(drm.Render, in3D((*session).getparam)),
	reqResourceCreate: drm.On(drm.Render, in3D((*session).resourceCreate)),
	reqResourceInfo:   drm.On(drm.Render, in3D((*session).resourceInfo)),
	reqTransferFrom:   drm.On(drm.Render, in3D((*session).transferFrom)),
	reqTransferTo:     drm.On(drm.Render, in3D((*session).transferTo)),
	reqWait:           drm.On(drm.Render, in3D((*session).wait)),
	reqGetCaps:        drm.On(drm.Render, in3D((*session).getCaps)),
}

// Commands makes g a drm.Commander.
func (g *GPU) Commands() map[uint8]drm.Call { return commands }
