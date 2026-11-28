// seal.go - K(0) sealed for the verifier (W37-S04): with the verifier's
// X25519 public key (/etc/audit/verifier.pub, 64 hex digits), a fresh
// ephemeral key agrees a secret with it, and K(0) goes out under
// AES-256-GCM keyed by SHA-256("burrow-audit-seal" || secret || epk ||
// pub); only the holder of the private key (auditverify -key) opens it.
// Without a verifier key the seal is "none" and K(0) is written in the
// clear: the chain then catches damage and careless edits, not a
// deliberate rewrite, and the boot says so. Docs: WAVE-37-audit.md.
package audit

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

const sealAlg = "x25519-aes256gcm"

// Seal is K(0) for the verifier holding pub (nil: unsealed).
func Seal(pub []byte, k0 [32]byte, rnd io.Reader) (map[string]string, error) {
	if pub == nil {
		return map[string]string{"alg": "none", "key": hex.EncodeToString(k0[:])}, nil
	}
	if rnd == nil {
		rnd = rand.Reader
	}
	vk, err := ecdh.X25519().NewPublicKey(pub)
	if err != nil {
		return nil, fmt.Errorf("audit: verifier key: %v", err)
	}
	eph, err := ecdh.X25519().GenerateKey(rnd)
	if err != nil {
		return nil, err
	}
	secret, err := eph.ECDH(vk)
	if err != nil {
		return nil, err
	}
	box, err := boxOf(secret, eph.PublicKey().Bytes(), pub)
	if err != nil {
		return nil, err
	}
	ct := box.Seal(nil, make([]byte, box.NonceSize()), k0[:], nil) // a fresh key each time: one nonce is safe
	return map[string]string{"alg": sealAlg, "epk": hex.EncodeToString(eph.PublicKey().Bytes()), "box": hex.EncodeToString(ct)}, nil
}

func boxOf(secret, epk, pub []byte) (cipher.AEAD, error) {
	h := sha256.New()
	h.Write([]byte("burrow-audit-seal"))
	h.Write(secret)
	h.Write(epk)
	h.Write(pub)
	block, err := aes.NewCipher(h.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Unseal opens a seal with the verifier's private key (nil for "none").
func Unseal(seal map[string]string, priv []byte) ([32]byte, error) {
	var k0 [32]byte
	switch seal["alg"] {
	case "none":
		b, err := hex.DecodeString(seal["key"])
		if err != nil || len(b) != 32 {
			return k0, errors.New("audit: an unsealed key that is not 32 bytes")
		}
		copy(k0[:], b)
		return k0, nil
	case sealAlg:
	default:
		return k0, fmt.Errorf("audit: seal %q", seal["alg"])
	}
	if priv == nil {
		return k0, errors.New("audit: the key is sealed: give the verifier's private key")
	}
	sk, err := ecdh.X25519().NewPrivateKey(priv)
	if err != nil {
		return k0, err
	}
	epk, err1 := hex.DecodeString(seal["epk"])
	ct, err2 := hex.DecodeString(seal["box"])
	if err1 != nil || err2 != nil {
		return k0, errors.New("audit: a seal that is not hex")
	}
	ek, err := ecdh.X25519().NewPublicKey(epk)
	if err != nil {
		return k0, err
	}
	secret, err := sk.ECDH(ek)
	if err != nil {
		return k0, err
	}
	box, err := boxOf(secret, epk, sk.PublicKey().Bytes())
	if err != nil {
		return k0, err
	}
	pt, err := box.Open(nil, make([]byte, box.NonceSize()), ct, nil)
	if err != nil || len(pt) != 32 {
		return k0, errors.New("audit: the seal does not open with this key")
	}
	copy(k0[:], pt)
	return k0, nil
}

// NewVerifierKey makes a key pair: the private key for auditverify, the
// public one for /etc/audit/verifier.pub.
func NewVerifierKey() (priv, pub []byte, err error) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	return k.Bytes(), k.PublicKey().Bytes(), nil
}
