package block

// flushrefused_test.go - FlushRefused finds the driver's disk below a
// partition and the counters, and calls no other disk a liar.

import "testing"

type refuser struct{ *RAM }

func (refuser) FlushRefused() bool { return true }

type part struct{ Device }

func (p part) Under() Device { return p.Device }

func TestFlushRefused(t *testing.T) {
	bad := &refuser{NewRAM(make([]byte, 4096), 512)}
	for name, tc := range map[string]struct {
		d    Device
		want bool
	}{
		"the disk":            {bad, true},
		"counted":             {count(bad), true},
		"a partition of it":   {part{count(bad)}, true},
		"a disk that flushes": {part{count(NewRAM(make([]byte, 4096), 512))}, false},
	} {
		if got := FlushRefused(tc.d); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
