// layout.go - V4L2's request numbers and structures on x86-64, from
// <linux/videodev2.h> (printed by a C program against Linux's header).
package v4l2

import "encoding/binary"

var le = binary.LittleEndian

const (
	queryCap      = 0x80685600
	enumFmt       = 0xC0405602
	getFmt        = 0xC0D05604
	setFmt        = 0xC0D05605
	reqBufs       = 0xC0145608
	queryBuf      = 0xC0585609
	qBuf          = 0xC058560F
	dqBuf         = 0xC0585611
	streamOn      = 0x40045612
	streamOff     = 0x40045613
	getParm       = 0xC0CC5615
	setParm       = 0xC0CC5616
	enumInput     = 0xC050561A
	getCtrl       = 0xC008561B
	setCtrl       = 0xC008561C
	queryCtrl     = 0xC0445624
	queryMenu     = 0xC02C5625
	getInput      = 0x80045626
	setInput      = 0xC0045627
	tryFmt        = 0xC0D05640
	getPriority   = 0x80045643
	setPriority   = 0x40045644
	getExtCtrls   = 0xC0205647
	setExtCtrls   = 0xC0205648
	tryExtCtrls   = 0xC0205649
	enumSizes     = 0xC02C564A
	enumIntervals = 0xC034564B
	queryExtCtrl  = 0xC0E85667
	dqEvent       = 0x80885659
	subscribe     = 0x4020565A
	unsubscribe   = 0x4020565B
)

const (
	typeCapture = 1 // V4L2_BUF_TYPE_VIDEO_CAPTURE
	memoryMmap  = 1
	fieldNone   = 1

	capCapture    = 0x1
	capExtFormat  = 0x200000
	capStreaming  = 0x04000000
	capDeviceCaps = 0x80000000
	kernelVersion = 6<<16 | 6<<8

	fmtCompressed = 1
	privMagic     = 0xFEEDCAFE
	colorSRGB     = 8

	bufMapped    = 0x1
	bufQueued    = 0x2
	bufDone      = 0x4
	bufMonotonic = 0x2000
	bufRequest   = 0x800000 // V4L2_BUF_FLAG_REQUEST_FD
	bufStart     = 0x10000  // the time is when the picture began

	bufCapMmap     = 0x1
	bufCapOrphaned = 0x10 // buffers may be let go while still mapped

	capTimePerFrame = 0x1000
	discrete        = 1
	unitsPerSecond  = 10_000_000 // of a rate, 100 ns
	inputCamera     = 2

	ctrlInteger  = 1
	ctrlBoolean  = 2
	ctrlMenu     = 3
	ctrlNext     = 0x80000000
	ctrlIDMask   = 0x0FFFFFFF
	ctrlClassOf  = 0x0FFF0000
	ctrlClass    = 6
	ctrlNoAccess = 0x4 | 0x40 // read only, write only: a class
	whichDefault = 0x0F000000
	whichRequest = 0x0F010000
	extCtrlBytes = 20
	maxExtCtrls  = 1024
)

const (
	eventAll     = 0
	eventCtrl    = 3
	eventInitial = 1 // send one at once
	eventOwn     = 2
	changedValue = 1
	changedFlags = 2
)

// The controls Burrow knows (V4L2_CID_*).
const (
	UserClass        = 0x980001 // the heading above them
	Brightness       = 0x980900
	Contrast         = 0x980901
	Saturation       = 0x980902
	Hue              = 0x980903
	AutoWhiteBalance = 0x98090C
	Gamma            = 0x980910
	Gain             = 0x980913
	PowerLine        = 0x980918
	WhiteBalance     = 0x98091A
	Sharpness        = 0x98091B
	Backlight        = 0x98091C
)

// FourCC is a format's name of four letters.
func FourCC(s string) uint32 { return le.Uint32([]byte(s)) }

// text puts s into b, which keeps a NUL at its end.
func text(b []byte, s string) { copy(b[:len(b)-1], s) }
