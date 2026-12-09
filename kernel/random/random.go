// Package random is the kernel's source of random bytes: getrandom(2),
// /dev/random, /dev/urandom and every program's AT_RANDOM read Kernel. Since
// W37-S01 it is ChaCha20 with fast key erasure (chacha.go), fit for
// cryptography once boot has mixed in a seed from the CPU (RDSEED, else
// RDRAND, with TSC jitter always added; arch/amd64.Entropy). Until then it
// starts from crypto/rand, which the nucleus serves from its own generator
// over the same sources, so no read ever comes from an unseeded state.
// Boot reseeds it on a timer (cmd/kernel), and writes mix in.
//
// It never blocks: it is seeded before any process starts. It must never
// be restarted from a seed it already had (Mix folds in, it never resets).
// Docs: docs/04-plan/waves/WAVE-37-audit.md, POSIX_COVERAGE.md.
package random

import (
	"crypto/rand"
	"sync"
)

// Source is safe for concurrent use; it is a devfs device as it stands.
type Source struct {
	mu sync.Mutex
	d  drbg
}

// New starts a generator from seed alone: the same seed, the same stream
// (tests, and Kernel's first state).
func New(seed [32]byte) *Source {
	s := &Source{}
	s.d.key = seed
	return s
}

// Kernel starts from crypto/rand until boot mixes in the CPU's entropy.
var Kernel = New(runtimeSeed())

func runtimeSeed() (seed [32]byte) {
	rand.Read(seed[:]) // never fails (Go 1.24+): it would crash the kernel first
	return seed
}

// Mix folds entropy into the state; what it gave before is not repeated
// and the old state cannot be recovered from the new one.
func (s *Source) Mix(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.mix(b)
}

// Read fills p; it never fails and never blocks.
func (s *Source) Read(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.read(p)
	return len(p), nil
}

// Seek goes nowhere and succeeds, as Linux's /dev/urandom (noop_llseek):
// tail -c N seeks to the end first and then reads N bytes (BUG-0186: an
// ESPIPE sent it reading forever).
func (s *Source) Seek(int64, int) (int64, error) { return 0, nil }

// Write mixes p in, as Linux mixes writes to /dev/random and /dev/urandom
// in (without crediting entropy: nothing here counts it).
func (s *Source) Write(p []byte) (int, error) {
	s.Mix(p)
	return len(p), nil
}
