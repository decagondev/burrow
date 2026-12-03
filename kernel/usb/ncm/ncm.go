// Package ncm is CDC-NCM's framing (W42-S04): the NTB parameters a
// device gives (GET_NTB_PARAMETERS), NTH16 and NDP16 blocks built from
// several frames at the divisor, remainder and alignment the device names
// (block.go), and received blocks split into their frames with every
// signature, index and length checked against the block (split.go). Only
// the 16-bit format is spoken; NTB32 and CRC'd datagrams (NCM1) are
// refused. Pure: never talks to a device. NCM 1.0 §3, §6.2.1. Docs:
// docs/04-plan/waves/WAVE-42-usb-tethering.md (S04).
package ncm

import (
	"encoding/binary"
	"errors"
)

// Signatures and sizes (NCM 1.0 §3.2, §3.3).
const (
	SigNTH16       = 0x484D434E // "NCMH"
	SigNTH32       = 0x686D636E // "ncmh"
	SigNDP16       = 0x304D434E // "NCM0": no CRC
	SigNDP16CRC    = 0x314D434E // "NCM1"
	NTH16Bytes     = 12
	NDP16MinBytes  = 16 // the header and the terminating entry
	ndp16Header    = 8
	ndp16Entry     = 4
	ParamsBytes    = 28
	FormatNTB16    = 1 << 0
	FormatNTB32    = 1 << 1
	minAlign       = 4
	maxNDPs        = 16 // NDPs chained in one block before it is refused
	MinInMaxBytes  = 2048
	MinOutMaxBytes = 2048
)

var (
	ErrShort     = errors.New("ncm: short")
	ErrSignature = errors.New("ncm: bad signature")
	ErrIndex     = errors.New("ncm: index outside the block")
	ErrFormat    = errors.New("ncm: no 16-bit blocks")
)

// Params is GET_NTB_PARAMETERS's answer (NCM 1.0 §6.2.1, table 6-3),
// made sane as Linux's cdc_ncm makes it: a divisor that is not a power
// of two at least 4 becomes 4, a remainder not below it 0, an alignment
// not a power of two at least 4 becomes 4.
type Params struct {
	Formats         uint16
	InMaxBytes      uint32
	InDivisor       uint16
	InRemainder     uint16
	InAlign         uint16
	OutMaxBytes     uint32
	OutDivisor      uint16
	OutRemainder    uint16
	OutAlign        uint16
	OutMaxDatagrams uint16 // 0: no limit
}

// ParseParams reads the parameters and refuses a device without 16-bit
// blocks or with blocks too small for a frame.
func ParseParams(b []byte) (Params, error) {
	if len(b) < ParamsBytes || int(le16(b)) < ParamsBytes {
		return Params{}, ErrShort
	}
	p := Params{
		Formats:         le16(b[2:]),
		InMaxBytes:      binary.LittleEndian.Uint32(b[4:]),
		InDivisor:       le16(b[8:]),
		InRemainder:     le16(b[10:]),
		InAlign:         le16(b[12:]),
		OutMaxBytes:     binary.LittleEndian.Uint32(b[16:]),
		OutDivisor:      le16(b[20:]),
		OutRemainder:    le16(b[22:]),
		OutAlign:        le16(b[24:]),
		OutMaxDatagrams: le16(b[26:]),
	}
	if p.Formats&FormatNTB16 == 0 {
		return Params{}, ErrFormat
	}
	if p.InMaxBytes < MinInMaxBytes || p.OutMaxBytes < MinOutMaxBytes {
		return Params{}, ErrShort
	}
	p.InDivisor, p.InRemainder = sane(p.InDivisor, p.InRemainder)
	p.OutDivisor, p.OutRemainder = sane(p.OutDivisor, p.OutRemainder)
	p.InAlign, _ = sane(p.InAlign, 0)
	p.OutAlign, _ = sane(p.OutAlign, 0)
	return p, nil
}

func sane(div, rem uint16) (uint16, uint16) {
	if div < minAlign || div&(div-1) != 0 {
		div = minAlign
	}
	if rem >= div {
		rem = 0
	}
	return div, rem
}

func le16(b []byte) uint16 { return binary.LittleEndian.Uint16(b) }

func put16(b []byte, v int) { binary.LittleEndian.PutUint16(b, uint16(v)) }

// alignUp is the first offset at or after off with off%div == rem.
func alignUp(off, div, rem int) int {
	return off + ((rem-off%div)+div)%div
}
