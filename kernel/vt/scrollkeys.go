package vt

// scrollkeys.go - Shift+PageUp and Shift+PageDown, the console's own keys
// for its history (W51-S01), picked out of scancode set 1 as they pass on
// the way to the terminal. Pure: keeps only the shift keys' state and the
// 0xE0 prefix; never decides whether the console may scroll (the caller
// knows whether a program owns the screen).
// Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S01).

// Scancode set 1 make codes, after an 0xE0 prefix for the page keys.
const (
	scLShift   = 0x2A
	scRShift   = 0x36
	scPageUp   = 0x49
	scPageDown = 0x51
)

// ScrollKeys follows the shift keys and reports the page keys pressed
// with one held.
type ScrollKeys struct {
	lshift, rshift, e0 bool
}

// Feed takes one scancode and says what it asks of the console's view:
// +1 a page back (Shift+PageUp), -1 a page forward (Shift+PageDown), 0
// nothing. A page key's release is not reported.
func (s *ScrollKeys) Feed(sc byte) int {
	if sc == prefixE0 {
		s.e0 = true
		return 0
	}
	ext := s.e0
	s.e0 = false
	code, down := sc&^releaseBit, sc&releaseBit == 0
	switch {
	case ext && (code == scLShift || code == scRShift):
		return 0 // the fake shifts some keyboards wrap around grey keys
	case code == scLShift:
		s.lshift = down
	case code == scRShift:
		s.rshift = down
	case ext && down && (s.lshift || s.rshift) && code == scPageUp:
		return 1
	case ext && down && (s.lshift || s.rshift) && code == scPageDown:
		return -1
	}
	return 0
}
