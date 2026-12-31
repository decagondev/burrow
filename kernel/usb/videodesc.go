// videodesc.go reads a webcam's descriptors (W60-S07; USB video class 1.0,
// 1.1 and 1.5, §3.7 to §3.10): the processing unit with its settings, and
// each streaming interface's formats, sizes, rates and the alternate
// settings that carry them. What Burrow does not know (H.264, extension
// units) is passed over; nothing is trusted to be as long as it says.
// Pure: never talks to a device. The descriptors are Interface.Extra's,
// which begin at the type byte. Docs: docs/man/man4/video.4.
package usb

import (
	"cmp"
	"encoding/binary"
	"slices"

	"burrow/kernel/v4l2"
)

const (
	ClassVideo       = 0x0E
	subclassVideoCtl = 1

	vcHeader     = 0x01 // subtypes in the control interface
	vcProcessing = 0x05

	vsInputHeader       = 0x01 // and in a streaming one
	vsFormatPlain       = 0x04
	vsFramePlain        = 0x05
	vsFormatMJPEG       = 0x06
	vsFrameMJPEG        = 0x07
	vsFormatFrameBased  = 0x10
	maxPictureSide      = 8192
	maxPictureBytes     = 32 << 20
	maxVideoRates       = 32
	defaultPictureEvery = 333333 // a thirtieth of a second, in 100 ns
)

// plainFormats are the uncompressed ones, by the first letters of their
// GUID; the rest of it is always the same.
var plainFormats = map[string]v4l2.Format{
	"YUY2": {FourCC: v4l2.FourCC("YUYV"), Name: "YUYV 4:2:2", RowBytes: 2},
	"UYVY": {FourCC: v4l2.FourCC("UYVY"), Name: "UYVY 4:2:2", RowBytes: 2},
	"NV12": {FourCC: v4l2.FourCC("NV12"), Name: "Y/UV 4:2:0", RowBytes: 1},
	"Y800": {FourCC: v4l2.FourCC("GREY"), Name: "8-bit Greyscale", RowBytes: 1},
}

// videoFunction is a camera as its descriptors tell of it.
type videoFunction struct {
	ctl      uint8 // its control interface
	uvc      uint16
	unit     uint8  // the processing unit, 0 if there is none
	settings uint32 // bmControls: which settings it has
	formats  []videoFormat
}

// videoFormat is a format with its indexes and where it is streamed.
type videoFormat struct {
	v4l2.Format
	index  uint8
	frames []uint8 // each size's index
	ifc    Interface
}

// parseVideo reads the function ctl controls.
func parseVideo(cfg Config, ctl Interface) videoFunction {
	f := videoFunction{ctl: ctl.Number}
	var streams []uint8
	for _, d := range ctl.Extra {
		switch {
		case len(d) >= 11 && d[1] == vcHeader:
			f.uvc = binary.LittleEndian.Uint16(d[2:])
			streams = d[11:min(len(d), 11+int(d[10]))]
		case len(d) >= 8 && d[1] == vcProcessing && f.unit == 0:
			f.unit = d[2]
			for i := range min(int(d[6]), 3, len(d)-7) {
				f.settings |= uint32(d[7+i]) << (8 * i)
			}
		}
	}
	for _, n := range streams {
		if ifc, ok := cfg.Interface(n); ok && ifc.Class == ClassVideo && ifc.SubClass == subclassStream {
			f.formats = append(f.formats, parseFormats(ifc)...)
		}
	}
	return f
}

// parseFormats reads one streaming interface's formats: a format's sizes
// follow it. One without a size Burrow can use is left out.
func parseFormats(ifc Interface) []videoFormat {
	var out []videoFormat
	var cur *videoFormat
	bits := 0
	for _, d := range ifc.Extra {
		if len(d) < 4 {
			continue
		}
		switch d[1] {
		case vsFormatPlain:
			cur = nil
			if len(d) < 21 {
				continue
			}
			if f, ok := plainFormats[string(d[4:8])]; ok {
				bits = int(d[20])
				cur = &videoFormat{Format: f, index: d[2], ifc: ifc}
			}
		case vsFormatMJPEG:
			cur, bits = &videoFormat{index: d[2], ifc: ifc,
				Format: v4l2.Format{FourCC: v4l2.FourCC("MJPG"), Name: "Motion-JPEG", Compressed: true}}, 0
		case vsFormatFrameBased:
			cur = nil
		case vsFramePlain, vsFrameMJPEG:
			s, ok := parseSize(d, bits)
			if cur == nil || !ok {
				continue
			}
			cur.Sizes, cur.frames = append(cur.Sizes, s), append(cur.frames, d[2])
			if len(cur.Sizes) == 1 {
				out = append(out, *cur)
			}
			out[len(out)-1] = *cur
		}
	}
	return out
}

// parseSize reads a frame descriptor; bits is a pixel's size, 0 when compressed.
func parseSize(d []byte, bits int) (v4l2.Size, bool) {
	if len(d) < 25 {
		return v4l2.Size{}, false
	}
	le := binary.LittleEndian
	s := v4l2.Size{Width: int(le.Uint16(d[4:])), Height: int(le.Uint16(d[6:])),
		Bytes: int(le.Uint32(d[16:])), Default: le.Uint32(d[20:])}
	if s.Width == 0 || s.Height == 0 || s.Width > maxPictureSide || s.Height > maxPictureSide {
		return s, false
	}
	if bits > 0 {
		s.Bytes = s.Width * s.Height * bits / 8
	} else if s.Bytes == 0 || s.Bytes > maxPictureBytes {
		s.Bytes = 2 * s.Width * s.Height // some cameras say nothing, or nonsense
	}
	for i := 25; i+4 <= len(d) && len(s.Rates) < maxVideoRates; i += 4 {
		if v := le.Uint32(d[i:]); v != 0 {
			s.Rates = append(s.Rates, v)
		}
	}
	if d[24] == 0 && len(s.Rates) == 3 { // the least, the most and a step between
		s.Rates = s.Rates[:2]
	}
	if s.Default == 0 {
		s.Default = defaultPictureEvery
	}
	s.Rates = append(s.Rates, s.Default)
	slices.SortFunc(s.Rates, func(a, b uint32) int { return cmp.Compare(a, b) })
	s.Rates = slices.Compact(s.Rates)
	return s, s.Bytes > 0 && s.Bytes <= maxPictureBytes
}
