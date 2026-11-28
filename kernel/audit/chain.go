// chain.go - the stored record's chain (W37-S04): every line the store
// writes carries "prev", the previous line's mac, and "mac", the
// HMAC-SHA-256 of the line without its mac under the key of its place in
// the chain. The key moves forward every EpochLines lines, K(n+1) =
// SHA-256("evolve" || K(n)), and the old one is wiped, so a machine taken
// over later holds no key to rewrite what is already written (forward
// integrity). K(0) is sealed for the verifier in every log-start line
// (seal.go). An edited line fails its own mac; a removed or moved one
// breaks the next line's prev. Never decides what is recorded: the
// filter does. Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// EpochLines is how many lines share one key.
const EpochLines = 256

// Chain is the writer's side; not safe for concurrent use.
type Chain struct {
	key   [32]byte // K(epoch of next)
	next  uint64   // the place of the next line in the chain
	prev  string   // the last line's mac, "" before the first
	first [32]byte // K(0), kept only until it is sealed
}

// NewChain starts a chain with key k0.
func NewChain(k0 [32]byte) *Chain { return &Chain{key: k0, first: k0} }

func evolve(k [32]byte) [32]byte {
	return sha256.Sum256(append([]byte("evolve"), k[:]...))
}

// keyAt is K(epoch) from K(0).
func keyAt(k0 [32]byte, place uint64) [32]byte {
	k := k0
	for e := uint64(0); e < place/EpochLines; e++ {
		k = evolve(k)
	}
	return k
}

// Place is where the next line goes.
func (c *Chain) Place() uint64 { return c.next }

// Add chains one record line (a JSON object) and returns the stored line.
func (c *Chain) Add(line []byte) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(line, &m); err != nil {
		return nil, fmt.Errorf("audit: chain: %v", err)
	}
	return c.addFields(m)
}

func (c *Chain) addFields(m map[string]json.RawMessage) ([]byte, error) {
	delete(m, "mac")
	m["chain"], _ = json.Marshal(c.next)
	m["prev"], _ = json.Marshal(c.prev)
	body, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	mac := macOf(c.key, body)
	m["mac"], _ = json.Marshal(mac)
	out, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	c.prev = mac
	c.next++
	if c.next%EpochLines == 0 {
		k := evolve(c.key)
		wipe(c.key[:])
		c.key = k
	}
	return out, nil
}

// Forget wipes K(0) once it is sealed in the first line.
func (c *Chain) Forget() { wipe(c.first[:]) }

func macOf(k [32]byte, body []byte) string {
	h := hmac.New(sha256.New, k[:])
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// Start is a log-start line: a new chain's first, or a rotated file's
// first (the chain going on). after is the SHA-256 of the line before it
// in the file, "" for none: a later boot's chain is tied to what an
// earlier one left.
func (c *Chain) Start(now int64, seal map[string]string, after string) ([]byte, error) {
	m := map[string]json.RawMessage{}
	put := func(k string, v any) { m[k], _ = json.Marshal(v) }
	put("type", TypeAudit)
	put("op", "log-start")
	put("time", now)
	put("epoch_lines", EpochLines)
	put("seal", seal)
	put("after", after)
	return c.addFields(m)
}

// LineHash is the SHA-256 a later log-start's "after" names.
func LineHash(line []byte) string {
	s := sha256.Sum256(line)
	return hex.EncodeToString(s[:])
}
