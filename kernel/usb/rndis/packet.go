package rndis

// packet.go is RNDIS's data (W42-S03): each frame on a bulk pipe follows
// a 44-byte PACKET_MSG header whose DataOffset (from byte 8) and
// DataLength name it; one transfer may carry several such messages back
// to back, as Android's gadget batches them, and a message may carry
// padding after its data. A message whose lengths do not fit the transfer ends the
// transfer's frames with an error, after those before it. Never copies a
// received frame: the caller's each keeps it or copies it. Docs:
// docs/04-plan/waves/WAVE-42-usb-tethering.md (S03).

import "fmt"

// PacketHeaderBytes is PACKET_MSG's header (RNDIS §2.2.14).
const (
	PacketHeaderBytes = 44
	dataOffset        = PacketHeaderBytes - headerBytes
)

// Wrap is frame behind its PACKET_MSG header.
func Wrap(frame []byte) []byte {
	b := make([]byte, PacketHeaderBytes, PacketHeaderBytes+len(frame)+1)
	put(b, 0, MsgPacket)
	put(b, 4, uint32(PacketHeaderBytes+len(frame)))
	put(b, 8, dataOffset)
	put(b, 12, uint32(len(frame)))
	return append(b, frame...)
}

// WrapPadded is Wrap with a byte of padding inside the message when it
// would end on a packet's boundary, so the transfer ends with a short
// packet. The padding is not after the message: QEMU's usb-net would take
// a byte there for the start of the next message and lose that frame.
func WrapPadded(frame []byte, packet int) []byte {
	b := Wrap(frame)
	if packet > 0 && len(b)%packet == 0 {
		b = append(b, 0)
		put(b, 4, uint32(len(b)))
	}
	return b
}

// Unwrap calls each with every frame in one received transfer.
func Unwrap(b []byte, each func(frame []byte)) error {
	for len(b) >= headerBytes {
		typ, n := le(b, 0), int(le(b, 4))
		if typ != MsgPacket {
			return fmt.Errorf("rndis: message %#x on the data pipe", typ)
		}
		if n < PacketHeaderBytes || n > len(b) {
			return fmt.Errorf("%w: packet of %d bytes in %d", ErrLength, n, len(b))
		}
		off, size := headerBytes+int(le(b, 8)), int(le(b, 12))
		if off < PacketHeaderBytes || off+size > n || off+size < off {
			return fmt.Errorf("%w: data %d at %d in a packet of %d", ErrLength, size, off, n)
		}
		each(b[off : off+size])
		b = b[n:]
	}
	return nil
}
