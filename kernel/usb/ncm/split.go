// split.go takes a received NTB16 apart (W42-S04): the NTH16's signature,
// header length and block length, then each NDP16 in its chain (at most
// maxNDPs, so a loop ends) with its signature and length, and each
// datagram's index and length inside the block. Anything out of place
// refuses the rest of the block; datagrams before the fault are already
// delivered, as Linux's cdc_ncm_rx_fixup does. Never reads outside b.
// NCM 1.0 §3.2.1, §3.3.1. Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md.
package ncm

import "encoding/binary"

// Split calls each with every datagram of the block in b.
func Split(b []byte, each func(frame []byte)) error {
	if len(b) < NTH16Bytes {
		return ErrShort
	}
	if binary.LittleEndian.Uint32(b) != SigNTH16 || le16(b[4:]) != NTH16Bytes {
		return ErrSignature
	}
	n := int(le16(b[8:]))
	if n < NTH16Bytes || n > len(b) {
		return ErrIndex
	}
	b = b[:n]
	at := int(le16(b[10:]))
	for i := 0; at != 0; i++ {
		if i == maxNDPs {
			return ErrIndex
		}
		next, err := splitNDP(b, at, each)
		if err != nil {
			return err
		}
		at = next
	}
	return nil
}

// splitNDP delivers the datagrams of the NDP16 at at and returns the next
// NDP's index (0: none).
func splitNDP(b []byte, at int, each func([]byte)) (int, error) {
	if at < NTH16Bytes || at%minAlign != 0 || at+NDP16MinBytes > len(b) {
		return 0, ErrIndex
	}
	d := b[at:]
	if binary.LittleEndian.Uint32(d) != SigNDP16 {
		return 0, ErrSignature
	}
	l := int(le16(d[4:]))
	if l < NDP16MinBytes || l%minAlign != 0 || l > len(d) {
		return 0, ErrIndex
	}
	for e := ndp16Header; e+ndp16Entry <= l; e += ndp16Entry {
		idx, n := int(le16(d[e:])), int(le16(d[e+2:]))
		if idx == 0 || n == 0 {
			break // the terminating entry
		}
		if idx < NTH16Bytes || idx+n > len(b) {
			return 0, ErrIndex
		}
		each(b[idx : idx+n])
	}
	return int(le16(d[6:])), nil
}
