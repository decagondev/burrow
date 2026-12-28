// Package keymap is the console's keyboard layout (W56-S02): what each key
// gives with Shift, AltGr and Ctrl, in the form of Linux's KDGKBENT, so
// what a program reads with that ioctl and what a key types come from one
// table. The layout starts as US; KDSKBENT (busybox loadkmap) and
// /etc/vconsole.conf, through Parse, put another in its place. Type turns a
// key code into what it types. Pure: it never touches hardware, a file or
// the X server, which has its own layouts.
// Reference: <linux/keyboard.h>, Linux drivers/tty/vt/keyboard.c.
// Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S02).
package keymap

import (
	"sync"
	"sync/atomic"
)

// Linux's key types and the values among them that mean something here. An
// entry is type<<8 | value, or, from UnicodeMin up, a character ^ 0xF000.
const (
	ktLatin  = 0
	ktFn     = 1
	ktSpec   = 2
	ktPad    = 3
	ktDead   = 5
	ktCur    = 6
	ktShift  = 7
	ktLetter = 11
	ktDead2  = 13 // the value is the accent's own ASCII character

	Hole     = ktSpec<<8 | 0 // K_HOLE: nothing on this key in this table
	kEnter   = ktSpec<<8 | 1
	kCaps    = ktSpec<<8 | 7
	kNum     = ktSpec<<8 | 8
	kHold    = ktSpec<<8 | 9 // Scroll Lock
	kCompose = ktSpec<<8 | 14
	padStar  = 12 // K_PSTAR

	ucsFlip = 0xF000 // U(x) = x ^ 0xF000
	ktTypes = 16     // types are below this; above, the entry is a character

	// Modifiers (KG_*); a table's number is the sum of 1<<KG_*.
	kgShift, kgAltGr, kgCtrl, kgAlt = 0, 1, 2, 3
	Shift                           = 1 << kgShift
	AltGr                           = 1 << kgAltGr
	Ctrl                            = 1 << kgCtrl
	Alt                             = 1 << kgAlt

	Keys   = 128 // NR_KEYS
	Tables = 16  // every sum of the four modifiers
)

// Table is one set of modifiers' entries, by Linux key code.
type Table [Keys]uint16

// Map is a layout. A nil table has nothing on any key. Never changed once
// made: Set copies it.
type Map struct{ tables [Tables]*Table }

// Entry is what key gives in table t.
func (m *Map) Entry(t, key int) uint16 {
	if t >= Tables || key >= Keys || m.tables[t] == nil {
		return Hole
	}
	return m.tables[t][key]
}

func (m *Map) with(t, key int, v uint16) *Map {
	n := *m
	var tab Table
	if old := m.tables[t]; old != nil {
		tab = *old
	} else {
		for i := range tab {
			tab[i] = Hole
		}
	}
	tab[key] = v
	n.tables[t] = &tab
	return &n
}

var (
	current atomic.Pointer[Map]
	setMu   sync.Mutex
)

func init() { current.Store(us) }

// Current is the layout in use. Safe on the keyboard's IRQ goroutine.
func Current() *Map { return current.Load() }

// Use makes m the layout.
func Use(m *Map) { setMu.Lock(); current.Store(m); setMu.Unlock() }

// Set changes one key in one table of the layout in use (KDSKBENT); false:
// there is no such table or key.
func Set(t, key int, v uint16) bool {
	if t >= Tables || key <= 0 || key >= Keys {
		return false
	}
	setMu.Lock()
	defer setMu.Unlock()
	current.Store(current.Load().with(t, key, v))
	return true
}
