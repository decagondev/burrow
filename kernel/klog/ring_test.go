package klog

import (
	"fmt"
	"strings"
	"testing"
)

// BUG-0077: the log's last lines stay in memory for dmesg and for a boot
// that cannot find /bin/login.
func TestBug0077RingKeepsTheLastLines(t *testing.T) {
	r := NewRing(3)
	l := New(r, Info)
	for i := 0; i < 5; i++ {
		l.With("xhci").Infof("line %d", i)
	}
	fmt.Fprint(r, "half a ")
	got := strings.Join(r.Lines(), "|")
	if got != "[xhci] INFO: line 2|[xhci] INFO: line 3|[xhci] INFO: line 4" {
		t.Fatalf("%q", got)
	}
	fmt.Fprint(r, "line\n")
	if lines := r.Lines(); lines[len(lines)-1] != "half a line" || len(lines) != 3 {
		t.Fatalf("%q", lines)
	}
}
