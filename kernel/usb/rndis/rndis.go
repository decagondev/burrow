// Package rndis is Microsoft's Remote NDIS over USB (W42-S03), as Android
// phones share their connection and many adapters offer it beside CDC:
// control messages (INITIALIZE, QUERY, SET, KEEPALIVE, INDICATE_STATUS)
// carried by the class requests SEND_ENCAPSULATED_COMMAND and
// GET_ENCAPSULATED_RESPONSE, and frames on the bulk pipes each behind a
// PACKET_MSG header, several to one transfer as Android sends them. This
// file is the messages; conn.go the handshake; packet.go the frames.
// Pure: never touches a device, only a Transport. Every length a device
// sends is checked before it is used. Microsoft's RNDIS 1.0 specification
// §2-§4; Linux's rndis_host.c. Docs:
// docs/04-plan/waves/WAVE-42-usb-tethering.md (S03).
package rndis

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Message types (RNDIS §2.2); a completion is its request's type with the
// top bit set.
const (
	MsgPacket     = 0x00000001
	MsgInit       = 0x00000002
	MsgHalt       = 0x00000003
	MsgQuery      = 0x00000004
	MsgSet        = 0x00000005
	MsgReset      = 0x00000006
	MsgIndicate   = 0x00000007
	MsgKeepalive  = 0x00000008
	completion    = 0x80000000
	MsgInitDone   = MsgInit | completion
	MsgQueryDone  = MsgQuery | completion
	MsgSetDone    = MsgSet | completion
	MsgResetDone  = MsgReset | completion
	MsgKeepDone   = MsgKeepalive | completion
	headerBytes   = 8  // type, length
	initBytes     = 24 // INITIALIZE_MSG
	initDoneBytes = 52 // INITIALIZE_CMPLT
	queryBytes    = 28 // QUERY_MSG and SET_MSG before the buffer
	keepDoneBytes = 16
	majorVersion  = 1
	minorVersion  = 0
	bufferOffset  = 20 // a request's buffer, counted from RequestId (byte 8)
)

// Statuses (RNDIS §2.2.5) and the media indications (§2.2.12).
const (
	StatusSuccess       = 0x00000000
	StatusMediaConnect  = 0x4001000B
	StatusMediaDisconn  = 0x4001000C
	MediumEthernet      = 0x00000000
	mediaConnected      = 0 // OID_GEN_MEDIA_CONNECT_STATUS's answers
	mediaDisconnected   = 1
	defaultControlBytes = 1025 // Linux's CONTROL_BUFFER_SIZE
)

// OIDs (NDIS) the host asks or sets.
const (
	OIDMaxFrameSize   = 0x00010106
	OIDPacketFilter   = 0x0001010E
	OIDMediaConnect   = 0x00010114
	OIDPermanentAddr  = 0x01010101
	FilterDirected    = 0x01
	FilterAllMulticst = 0x04
	FilterBroadcast   = 0x08
)

// Errors.
var (
	ErrShort   = errors.New("rndis: message too short")
	ErrLength  = errors.New("rndis: bad length")
	ErrTimeout = errors.New("rndis: no answer")
)

// Message is one control message: its type, its request id (0 for an
// indication) and its whole bytes.
type Message struct {
	Type uint32
	ID   uint32
	B    []byte
}

// Parse checks a control message's header and length.
func Parse(b []byte) (Message, error) {
	if len(b) < headerBytes+4 {
		return Message{}, ErrShort
	}
	typ, n := le(b, 0), le(b, 4)
	if n < headerBytes+4 || int(n) > len(b) {
		return Message{}, fmt.Errorf("%w: %d of %d bytes", ErrLength, n, len(b))
	}
	m := Message{Type: typ, B: b[:n]}
	if typ != MsgIndicate {
		m.ID = le(b, 8)
	}
	return m, nil
}

// Status is a completion's status (byte 12).
func (m Message) Status() uint32 {
	if len(m.B) < 16 {
		return ^uint32(0)
	}
	return le(m.B, 12)
}

// buffer is a completion's or indication's buffer, at a length and an
// offset (counted from byte 8) read from at, checked against the message.
func (m Message) buffer(at int) ([]byte, error) {
	if len(m.B) < at+8 {
		return nil, ErrShort
	}
	n, off := int(le(m.B, at)), int(le(m.B, at+4))
	start := headerBytes + off
	if n == 0 {
		return nil, nil
	}
	if off <= 0 || start < at+8 || start+n > len(m.B) || start+n < start {
		return nil, fmt.Errorf("%w: buffer %d at %d", ErrLength, n, off)
	}
	return m.B[start : start+n], nil
}

// InitDone is what INITIALIZE_CMPLT says.
type InitDone struct {
	Status, Major, Minor, Medium   uint32
	MaxPackets, MaxTransfer, Align uint32
}

// ParseInitDone reads INITIALIZE_CMPLT.
func ParseInitDone(m Message) (InitDone, error) {
	if m.Type != MsgInitDone || len(m.B) < initDoneBytes {
		return InitDone{}, fmt.Errorf("%w: initialize completion of %d bytes", ErrShort, len(m.B))
	}
	return InitDone{Status: le(m.B, 12), Major: le(m.B, 16), Minor: le(m.B, 20), Medium: le(m.B, 28),
		MaxPackets: le(m.B, 32), MaxTransfer: le(m.B, 36), Align: le(m.B, 40)}, nil
}

// Init is INITIALIZE_MSG offering maxTransfer bytes a transfer to the host.
func Init(id, maxTransfer uint32) []byte {
	b := header(MsgInit, initBytes, id)
	put(b, 12, majorVersion)
	put(b, 16, minorVersion)
	put(b, 20, maxTransfer)
	return b
}

// Query is QUERY_MSG for oid with no buffer.
func Query(id, oid uint32) []byte {
	b := header(MsgQuery, queryBytes, id)
	put(b, 12, oid)
	return b
}

// Set is SET_MSG giving oid the value v.
func Set(id, oid uint32, v []byte) []byte {
	b := header(MsgSet, queryBytes, id)
	put(b, 12, oid)
	put(b, 16, uint32(len(v)))
	put(b, 20, bufferOffset)
	b = append(b, v...)
	put(b, 4, uint32(len(b)))
	return b
}

// KeepaliveDone answers a device's KEEPALIVE_MSG.
func KeepaliveDone(id uint32) []byte {
	b := header(MsgKeepDone, keepDoneBytes, id)
	put(b, 12, StatusSuccess)
	return b
}

func header(typ, n, id uint32) []byte {
	b := make([]byte, n)
	put(b, 0, typ)
	put(b, 4, n)
	put(b, 8, id)
	return b
}

func le(b []byte, at int) uint32     { return binary.LittleEndian.Uint32(b[at:]) }
func put(b []byte, at int, v uint32) { binary.LittleEndian.PutUint32(b[at:], v) }
