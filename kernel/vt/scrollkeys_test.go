package vt

// scrollkeys_test.go - Shift+PageUp/PageDown picked out of scancodes
// (W51-S01): either shift, the 0xE0 prefix required, the plain page keys
// and releases not reported, fake shifts ignored.

import "testing"

func TestScrollKeys(t *testing.T) {
	cases := []struct {
		name  string
		codes []byte
		want  []int // one per code
	}{
		{"left shift page up", []byte{0x2A, 0xE0, 0x49, 0xE0, 0xC9, 0xAA}, []int{0, 0, 1, 0, 0, 0}},
		{"right shift page down", []byte{0x36, 0xE0, 0x51}, []int{0, 0, -1}},
		{"no shift", []byte{0xE0, 0x49, 0xE0, 0x51}, []int{0, 0, 0, 0}},
		{"shift released", []byte{0x2A, 0xAA, 0xE0, 0x49}, []int{0, 0, 0, 0}},
		{"keypad 9 is not page up", []byte{0x2A, 0x49}, []int{0, 0}},
		{"a fake shift leaves the real one", []byte{0x2A, 0xE0, 0xAA, 0xE0, 0x49}, []int{0, 0, 0, 0, 1}},
	}
	for _, tc := range cases {
		var s ScrollKeys
		for i, sc := range tc.codes {
			if got := s.Feed(sc); got != tc.want[i] {
				t.Errorf("%s: code %d (%#x) = %d, want %d", tc.name, i, sc, got, tc.want[i])
			}
		}
	}
}
