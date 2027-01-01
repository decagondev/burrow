// report.go writes a codec down as text (W61-S01): every node's
// capabilities, amplifiers, connections and pin defaults, as the codec gives
// them, for the hardware report. It is enough to rebuild the codec in a
// host test (report_test.go), so a silent PC's hw.txt becomes a test
// without the PC. Reads only. Docs: docs/06-guides/REAL_HARDWARE.md.
package hda

import (
	"fmt"
	"strings"
	"sync"
)

const verbGetSubsystem = 0xF20 << 8

// Graph is the codec's lines: one for itself, one for each node.
func (c *Codec) Graph(v Verber) []string {
	get := func(nid int, verb uint32) uint32 {
		r, err := v.Verb(c.CAd, nid, verb)
		if err != nil {
			return 0
		}
		return r
	}
	param := func(nid int, p uint32) uint32 { return get(nid, verbGetParam|p) }
	lines := []string{fmt.Sprintf("codec %d id=%08x subsystem=%08x afg=%d pcm=%x ampin=%x ampout=%x", c.CAd, c.Vendor,
		get(c.AFG, verbGetSubsystem), c.AFG, param(c.AFG, paramPCM), param(c.AFG, paramInAmpCaps), param(c.AFG, paramOutAmpCaps))}
	for _, w := range c.sorted() {
		var b strings.Builder
		fmt.Fprintf(&b, "%02x caps=%x", w.NID, w.Caps)
		if w.Type == TypeOutput || w.Type == TypeInput {
			fmt.Fprintf(&b, " pcm=%x", param(w.NID, paramPCM))
		}
		if w.Caps&capAmpOverride != 0 && w.Caps&capInAmp != 0 {
			fmt.Fprintf(&b, " ampin=%x", param(w.NID, paramInAmpCaps))
		}
		if w.Caps&capAmpOverride != 0 && w.Caps&capOutAmp != 0 {
			fmt.Fprintf(&b, " ampout=%x", param(w.NID, paramOutAmpCaps))
		}
		if w.Type == TypePin {
			fmt.Fprintf(&b, " pin=%x config=%08x", w.PinCaps, w.Config)
			if w.senses() {
				fmt.Fprintf(&b, " sense=%x", get(w.NID, verbGetSense))
			}
		}
		if len(w.Conns) > 0 {
			b.WriteString(" from=")
			for i, n := range w.Conns {
				if i > 0 {
					b.WriteString(",")
				}
				fmt.Fprintf(&b, "%02x", n)
			}
		}
		lines = append(lines, b.String())
	}
	return lines
}

// found is every controller's part of the report.
var (
	foundMu sync.Mutex
	found   []func() []string
)

func reported(where string, c *Controller, codecs []*Codec) {
	foundMu.Lock()
	defer foundMu.Unlock()
	found = append(found, func() []string {
		var lines []string
		for _, codec := range codecs {
			for i, l := range codec.Graph(c) {
				if i == 0 {
					l = where + ": " + l
				} else {
					l = "  " + l
				}
				lines = append(lines, l)
			}
		}
		return lines
	})
}

// Report is every codec of every controller, read again now.
func Report() []string {
	foundMu.Lock()
	defer foundMu.Unlock()
	var lines []string
	for _, f := range found {
		lines = append(lines, f()...)
	}
	return lines
}
