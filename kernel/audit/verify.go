// verify.go - checking a stored log (W37-S04, kernel/cmd/auditverify):
// the files oldest first (audit.log.N .. audit.log.1, audit.log), every
// line's mac under the key of its place, every prev the line before's
// mac, every log-start's "after" the hash of the line before it, the seq
// rising. The first line that fails is named with why: its own mac (it
// was changed), its prev (a line before it was removed, or lines were
// moved), its place, its seq or its after. A file that begins mid-chain
// (an older one rotated away) is checked from its log-start, which
// repeats the seal. Never changes a file. Docs: WAVE-37-audit.md.
package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// File is one log file to check.
type File struct {
	Name string
	R    io.Reader
}

// Bad is the first line that does not check.
type Bad struct {
	File   string
	Line   int
	Seq    uint64
	Reason string
}

func (b *Bad) Error() string {
	return fmt.Sprintf("%s:%d: seq %d: %s", b.File, b.Line, b.Seq, b.Reason)
}

// Result is what a good log holds.
type Result struct {
	Lines, Chains int
	Sealed        bool // every chain's key was sealed, none in the clear
	Torn          bool // the last file ends in a part of a line: a write that did not finish
}

type verifier struct {
	priv    []byte
	k0      [32]byte
	started bool
	next    uint64
	prev    string
	seq     uint64
	last    []byte // the line before, in any file
	res     Result
}

// Verify checks files in order with the verifier's private key (nil: only
// unsealed logs check).
func Verify(files []File, priv []byte) (Result, error) {
	v := &verifier{priv: priv, res: Result{Sealed: true}}
	for i, f := range files {
		data, err := io.ReadAll(f.R)
		if err != nil {
			return v.res, fmt.Errorf("%s: %v", f.Name, err)
		}
		lines := bytes.Split(data, []byte("\n"))
		if tail := lines[len(lines)-1]; len(tail) > 0 && i == len(files)-1 {
			v.res.Torn = true // the disk filled, or the power went, mid-line
		} else if len(tail) > 0 {
			return v.res, &Bad{File: f.Name, Line: len(lines), Reason: "a part of a line before a later file: a write was cut"}
		}
		for n, line := range lines[:len(lines)-1] {
			if err := v.line(line); err != "" {
				return v.res, &Bad{File: f.Name, Line: n + 1, Seq: v.seqOf(line), Reason: err}
			}
			v.last = append(v.last[:0], line...)
			v.res.Lines++
		}
	}
	return v.res, nil
}

func (v *verifier) seqOf(line []byte) uint64 {
	var s struct{ Seq uint64 }
	json.Unmarshal(line, &s)
	return s.Seq
}

// line checks one line; "" is good, else why not.
func (v *verifier) line(line []byte) string {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(line, &m); err != nil {
		return "not a JSON record"
	}
	var hdr struct {
		Op    string
		Chain uint64
		Prev  string
		Mac   string
		Seq   uint64
		After *string
		Seal  map[string]string
	}
	if err := json.Unmarshal(line, &hdr); err != nil {
		return "a field of the wrong kind"
	}
	if hdr.Op == "log-start" && hdr.Seal != nil {
		if msg := v.start(hdr.Chain, hdr.Seal, hdr.After); msg != "" {
			return msg
		}
		if hdr.Chain != 0 && v.res.Lines == 0 { // the first file starts mid-chain: take its place
			v.next, v.prev = hdr.Chain, hdr.Prev
		}
	}
	if !v.started {
		return "no log-start before it"
	}
	delete(m, "mac")
	body, _ := json.Marshal(m)
	switch {
	case hdr.Mac != macOf(keyAt(v.k0, hdr.Chain), body):
		return "its mac does not match: the record was changed"
	case hdr.Chain != v.next:
		return fmt.Sprintf("it is at place %d, the chain is at %d: a record was removed or moved", hdr.Chain, v.next)
	case hdr.Prev != v.prev:
		return "its prev is not the mac before it: a record before it was removed, or records were moved"
	case hdr.Seq != 0 && hdr.Seq <= v.seq && hdr.Op != "log-start":
		return fmt.Sprintf("its seq does not rise (after %d): records were moved", v.seq)
	}
	if hdr.Seq != 0 {
		v.seq = hdr.Seq
	}
	v.next++
	v.prev = hdr.Mac
	return ""
}

// start opens a log-start's seal: a new chain (place 0) or one going on.
func (v *verifier) start(place uint64, seal map[string]string, after *string) string {
	k0, err := Unseal(seal, v.priv)
	if err != nil {
		return err.Error()
	}
	if seal["alg"] == "none" {
		v.res.Sealed = false
	}
	if place == 0 {
		if after != nil && *after != "" && (v.last == nil || *after != LineHash(v.last)) && v.res.Lines > 0 {
			return "its after is not the hash of the line before it: the end of the earlier boot's log was changed"
		}
		v.k0, v.started, v.next, v.prev, v.seq = k0, true, 0, "", 0
		v.res.Chains++
		return ""
	}
	if v.started && k0 != v.k0 {
		return "a rotated file's seal is not its chain's"
	}
	if !v.started {
		v.k0, v.started = k0, true
		v.res.Chains++
	}
	return ""
}
