package klog

// ring.go - the log's last lines kept in memory (BUG-0077): the console's
// dmesg prints them, and a boot that cannot find /bin/login shows the ones
// that say why, on a PC whose log otherwise went to COM1 alone.
// RULE: Write never blocks and never fails; old lines are dropped.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0077).

import (
	"strings"
	"sync"
)

// Ring is an io.Writer keeping the last Max lines written through it.
type Ring struct {
	mu      sync.Mutex
	max     int
	lines   []string
	partial strings.Builder
}

// NewRing keeps up to max lines.
func NewRing(max int) *Ring { return &Ring{max: max} }

func (r *Ring) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range p {
		if b != '\n' {
			r.partial.WriteByte(b)
			continue
		}
		r.lines = append(r.lines, r.partial.String())
		r.partial.Reset()
		if len(r.lines) > r.max {
			r.lines = append(r.lines[:0], r.lines[len(r.lines)-r.max:]...)
		}
	}
	return len(p), nil
}

// Lines is a copy of the lines kept, oldest first.
func (r *Ring) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.lines...)
}
