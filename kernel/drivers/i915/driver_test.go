package i915

import "testing"

func TestTableEntries(t *testing.T) {
	for ctl, want := range map[uint32]int{0: 0, 0x40: 2 << 20 / 8, 0xC0: 1 << 20, 0x1C2: 1 << 20} {
		if got := (&gen9{}).tableEntries(ctl); got != want {
			t.Errorf("%#x: %d entries, want %d", ctl, got, want)
		}
	}
}
