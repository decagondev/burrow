// chacha.go - the ChaCha20 block function (RFC 8439 §2.3) and a generator
// over it with fast key erasure (W37-S01): each read runs the key forward
// first, so nothing it already gave out can be computed from the state
// left behind. It never decides where entropy comes from (random.go and
// arch/amd64's Entropy do). Docs: docs/04-plan/waves/WAVE-37-audit.md.
package random

import (
	"crypto/sha256"
	"encoding/binary"
	"math/bits"
)

const (
	keyBytes   = 32
	blockBytes = 64
	// chunkBytes is what one key gives out before it is replaced, so a big
	// read erases its key as often as small ones do.
	chunkBytes = 4096 - keyBytes
)

// "expand 32-byte k"
var sigma = [4]uint32{0x61707865, 0x3320646e, 0x79622d32, 0x6b206574}

func quarter(x *[16]uint32, a, b, c, d int) {
	x[a] += x[b]
	x[d] = bits.RotateLeft32(x[d]^x[a], 16)
	x[c] += x[d]
	x[b] = bits.RotateLeft32(x[b]^x[c], 12)
	x[a] += x[b]
	x[d] = bits.RotateLeft32(x[d]^x[a], 8)
	x[c] += x[d]
	x[b] = bits.RotateLeft32(x[b]^x[c], 7)
}

// block writes the 64-byte block for key, counter and nonce into out.
func block(key *[keyBytes]byte, counter uint32, nonce *[12]byte, out []byte) {
	var s, x [16]uint32
	copy(s[:4], sigma[:])
	for i := 0; i < 8; i++ {
		s[4+i] = binary.LittleEndian.Uint32(key[4*i:])
	}
	s[12] = counter
	for i := 0; i < 3; i++ {
		s[13+i] = binary.LittleEndian.Uint32(nonce[4*i:])
	}
	x = s
	for i := 0; i < 10; i++ {
		quarter(&x, 0, 4, 8, 12)
		quarter(&x, 1, 5, 9, 13)
		quarter(&x, 2, 6, 10, 14)
		quarter(&x, 3, 7, 11, 15)
		quarter(&x, 0, 5, 10, 15)
		quarter(&x, 1, 6, 11, 12)
		quarter(&x, 2, 7, 8, 13)
		quarter(&x, 3, 4, 9, 14)
	}
	for i := range x {
		binary.LittleEndian.PutUint32(out[4*i:], x[i]+s[i])
	}
}

// drbg is the generator's state: only a key. Not safe for concurrent use.
type drbg struct {
	key [keyBytes]byte
	buf [keyBytes + chunkBytes + blockBytes]byte
}

// mix folds b into the key: key = SHA-256(key || b).
func (d *drbg) mix(b []byte) {
	h := sha256.New()
	h.Write(d.key[:])
	h.Write(b)
	h.Sum(d.key[:0])
}

// read fills p, replacing the key before any of a chunk's bytes leave.
func (d *drbg) read(p []byte) {
	var nonce [12]byte
	for len(p) > 0 {
		n := min(len(p), chunkBytes)
		want := keyBytes + n
		for i, c := 0, uint32(0); i < want; i, c = i+blockBytes, c+1 {
			block(&d.key, c, &nonce, d.buf[i:])
		}
		copy(d.key[:], d.buf[:keyBytes])
		copy(p, d.buf[keyBytes:want])
		clear(d.buf[:want])
		p = p[n:]
	}
}
