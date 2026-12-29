package ntfs

// lznt1.go - NTFS's compression ([MS-XCA] 2.5): chunks of at most 4 KiB,
// each stored plain or as flags, single bytes and pairs that point back
// into the chunk. How a pair's 16 bits split into distance and length
// depends on how far into the chunk it stands. Never writes outside its
// output, whatever the input says.

const (
	chunkBytes      = 4096
	chunkCompressed = 0x8000
	chunkSignature  = 0x7000
	chunkSigValue   = 0x3000
)

// unpackLZNT1 fills out from in; what the chunks leave out is zeros.
func unpackLZNT1(out, in []byte) error {
	clear(out)
	for len(out) > 0 && len(in) >= 2 {
		h := le.Uint16(in)
		if h == 0 { // the end
			return nil
		}
		n := int(h&0xFFF) + 1
		in = in[2:]
		if h&chunkSignature != chunkSigValue || n > len(in) {
			return damaged("a compressed chunk %#x", h)
		}
		chunk := out[:min(chunkBytes, len(out))]
		if h&chunkCompressed == 0 {
			copy(chunk, in[:n])
		} else if !unpackChunk(chunk, in[:n]) {
			return damaged("a compressed chunk points outside itself")
		}
		in, out = in[n:], out[len(chunk):]
	}
	return nil
}

func unpackChunk(out, in []byte) bool {
	at := 0
	for len(in) > 0 {
		flags := in[0]
		in = in[1:]
		for bit := 0; bit < 8 && len(in) > 0; bit++ {
			if flags>>bit&1 == 0 {
				if at >= len(out) {
					return false
				}
				out[at] = in[0]
				at, in = at+1, in[1:]
				continue
			}
			if len(in) < 2 || at == 0 {
				return false
			}
			pair := int(le.Uint16(in))
			in = in[2:]
			shift := 12 // bits of length; the rest is the distance
			for i := at - 1; i >= 0x10; i >>= 1 {
				shift--
			}
			back, n := pair>>shift+1, pair&(1<<shift-1)+3
			if back > at || at+n > len(out) {
				return false
			}
			for ; n > 0; n-- { // one by one: the copy may overlap itself
				out[at] = out[at-back]
				at++
			}
		}
	}
	return true
}
