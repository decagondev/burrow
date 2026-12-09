package random

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func unhex(t *testing.T, s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// RFC 8439 §2.3.2: the block function's test vector.
func TestChaCha20BlockRFC8439(t *testing.T) {
	var key [32]byte
	for i := range key {
		key[i] = byte(i)
	}
	var nonce [12]byte
	copy(nonce[:], unhex(t, "000000090000004a00000000"))
	out := make([]byte, 64)
	block(&key, 1, &nonce, out)
	want := unhex(t, "10f1e7e4d13b5915500fdd1fa32071c4c7d1f4c733c068030422aa9ac3d46c4e"+
		"d2826446079faa0914c2d705d98b02a2b5129cd1de164eb9cbd083e8a2503c4e")
	if !bytes.Equal(out, want) {
		t.Fatalf("block = %x\nwant    %x", out, want)
	}
}

// RFC 8439 §2.4.2's keystream (the sunscreen text's), counter 1 onwards:
// two blocks, as read() makes them.
func TestChaCha20KeystreamRFC8439(t *testing.T) {
	var key [32]byte
	for i := range key {
		key[i] = byte(i)
	}
	var nonce [12]byte
	copy(nonce[:], unhex(t, "000000000000004a00000000"))
	ks := make([]byte, 128)
	block(&key, 1, &nonce, ks)
	block(&key, 2, &nonce, ks[64:])
	plain := []byte("Ladies and Gentlemen of the class of '99: If I could offer you only one tip for the future, sunscreen would be it.")
	want := unhex(t, "6e2e359a2568f98041ba0728dd0d6981e97e7aec1d4360c20a27afccfd9fae0b"+
		"f91b65c5524733ab8f593dabcd62b3571639d624e65152ab8f530c359f0861d8"+
		"07ca0dbf500d6a6156a38e088a22b65e52bc514d16ccf806818ce91ab7793736"+
		"5af90bbf74a35be6b40b8eedf2785e42874d")
	for i := range plain {
		plain[i] ^= ks[i]
	}
	if !bytes.Equal(plain, want) {
		t.Fatalf("ciphertext = %x\nwant         %x", plain, want)
	}
}

func TestSeedDecides(t *testing.T) {
	var seed [32]byte
	seed[0] = 7
	a, b := New(seed), New(seed)
	x, y := make([]byte, 37), make([]byte, 37) // not a multiple of a block
	a.Read(x)
	b.Read(y)
	if !bytes.Equal(x, y) {
		t.Fatal("one seed gave two streams")
	}
	b.Mix([]byte{8})
	b.Read(y)
	a.Read(x)
	if bytes.Equal(x, y) {
		t.Fatal("mixing changed nothing")
	}
}

// Fast key erasure: after a read the key is not the one that made it, and
// two reads never give the same bytes.
func TestKeyErased(t *testing.T) {
	var seed [32]byte
	s := New(seed)
	before := s.d.key
	x := make([]byte, 64)
	s.Read(x)
	if s.d.key == before {
		t.Fatal("the key survived a read")
	}
	y := make([]byte, 64)
	s.Read(y)
	if bytes.Equal(x, y) {
		t.Fatal("two reads repeated")
	}
}

// A big read is cut into chunks, each under its own key, and is still the
// same stream as reading chunk by chunk.
func TestBigReadChunks(t *testing.T) {
	var seed [32]byte
	a, b := New(seed), New(seed)
	big := make([]byte, 3*chunkBytes+5)
	a.Read(big)
	var parts []byte
	for left := len(big); left > 0; {
		n := min(left, chunkBytes)
		p := make([]byte, n)
		b.Read(p)
		parts = append(parts, p...)
		left -= n
	}
	if !bytes.Equal(big, parts) {
		t.Fatal("a big read is not the chunks' stream")
	}
	if bytes.Equal(big[:chunkBytes], big[chunkBytes:2*chunkBytes]) {
		t.Fatal("two chunks repeated")
	}
}

func TestWriteMixes(t *testing.T) {
	var seed [32]byte
	a, b := New(seed), New(seed)
	if n, err := b.Write([]byte("entropy")); n != 7 || err != nil {
		t.Fatalf("Write = %d, %v", n, err)
	}
	x, y := make([]byte, 32), make([]byte, 32)
	a.Read(x)
	b.Read(y)
	if bytes.Equal(x, y) {
		t.Fatal("a write mixed nothing in")
	}
}

func TestKernelLooksRandom(t *testing.T) {
	b := make([]byte, 4096)
	if n, err := Kernel.Read(b); n != len(b) || err != nil {
		t.Fatalf("Read = %d, %v", n, err)
	}
	var count [256]int
	for _, c := range b {
		count[c]++
	}
	for v, n := range count {
		if n > 64 { // 16 expected; a stuck generator fails this at once
			t.Fatalf("byte %#x appears %d times in 4096", v, n)
		}
	}
}

// BUG-0186: /dev/urandom seeks nowhere and succeeds, as Linux's: tail -c N
// seeks to the end before it reads.
func TestSeekSucceedsBUG0186(t *testing.T) {
	if off, err := New([32]byte{}).Seek(-4096, 2); off != 0 || err != nil {
		t.Errorf("Seek = %d, %v; want 0, nil", off, err)
	}
}
