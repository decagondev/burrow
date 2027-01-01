//go:build burrow

package main

import (
	"image"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"burrow/kernel/driver"
	"burrow/kernel/drivers/bga"
	"burrow/kernel/evdev"
	"burrow/kernel/fbdev"
	"burrow/kernel/fs/devfs"
	"burrow/kernel/gfx"
	"burrow/kernel/tty"
)

// Screen layout (tests/smoke/expect/boot_to_go.screen checks pixels of it):
// a band in the gopher's blues with the title, the text console below.
const (
	bandHeight = 96
	titleScale = 6
)

var (
	bandLeft  = gfx.RGB(0x00, 0x7D, 0x9C)
	bandRight = gfx.RGB(0x5D, 0xC9, 0xE2)
	titleInk  = gfx.RGB(0xFF, 0xFF, 0xFF)
	textInk   = gfx.RGB(0xE6, 0xE6, 0xE6)
	textPaper = gfx.RGB(0x1E, 0x1E, 0x28)
)

// consoleOut is where console text goes: serial from the start, the screen
// once its driver is up. /dev/console writes here too.
type consoleOut struct {
	mu sync.Mutex
	ws []io.Writer
}

func (c *consoleOut) Add(w io.Writer) { c.mu.Lock(); c.ws = append(c.ws, w); c.mu.Unlock() }

func (c *consoleOut) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, w := range c.ws {
		w.Write(p)
	}
	return len(p), nil
}

// startScreen draws the splash and returns the on-screen console, or nil
// when there is no framebuffer (the console then stays serial-only).
func startScreen() *gfx.Console {
	fb := bga.Screen()
	if fb == nil {
		return nil
	}
	band := image.Rect(0, 0, fb.Width, bandHeight)
	fb.Gradient(band, bandLeft, bandRight)
	fb.DrawText(24, 18, "Burrow", titleInk, titleScale)
	fb.DrawText(24+7*gfx.CellW*titleScale, 18+(gfx.GlyphH-1)*titleScale-gfx.GlyphH*2,
		"files and pixels from Go", titleInk, 2)
	con := gfx.NewConsole(fb, image.Rect(0, bandHeight, fb.Width, fb.Height), fontScale(fb.Width), textInk, textPaper)
	con.SetScrollback(scrollbackRows()) // W51-S01: Shift+PageUp (screenscroll.go)
	return con
}

// screenOut is the on-screen console. It stands aside while a program
// holds /dev/fb0 (W11-S01), has set KD_GRAPHICS (W14-S08) or shows something
// through /dev/dri (W61-S03), leaving it a black screen, and, when all let go, repaints the splash and starts a
// fresh console.
type screenOut struct {
	mu           sync.Mutex
	con          *gfx.Console
	fb, graphics bool
	card         bool   // W61-S03: a program shows its own picture through /dev/dri
	drew         func() // tells a card that shows a copy of the console's pixels; may be nil
	held         bool
	heldNow      atomic.Bool  // held, read without the lock by the keyboard (screenscroll.go)
	pages        chan int     // Shift+PageUp/PageDown, queued (screenscroll.go)
	reply        func([]byte) // the console's answers to queries, typed back (W34-S04)
}

// answerTo makes the screen console's answers to a program's queries (a
// device status report, gfx/vt.go) input of the console terminal, as on
// Linux's console. The console calls reply with its lock held, inside a
// write the terminal itself may be making, so the answer is only queued
// here (dropped when 16 are already waiting) and typed by a goroutine of
// its own once the terminal exists.
func (s *screenOut) answerTo(term *atomic.Pointer[tty.TTY]) {
	queue := make(chan []byte, 16)
	go func() {
		for b := range queue {
			if t := term.Load(); t != nil {
				t.InputAll(b) // one answer, one read (BUG-0220)
			}
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reply = func(b []byte) {
		select {
		case queue <- b:
		default:
		}
	}
	s.con.SetReply(s.reply)
}

func (s *screenOut) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held {
		return len(p), nil // the program owns the pixels; serial still has the text
	}
	defer s.tellCard()
	return s.con.Write(p)
}

func (s *screenOut) hold(fb bool) { s.set(func() { s.fb = fb }) }

func (s *screenOut) holdGraphics(g bool) { s.set(func() { s.graphics = g }) }

// set changes a reason to stand aside and acts when the result changes.
func (s *screenOut) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
	defer s.tellCard()
	held := s.fb || s.graphics || s.card
	if held == s.held {
		return
	}
	s.held = held
	s.heldNow.Store(held)
	if fb := bga.Screen(); held && fb != nil {
		fb.Fill(image.Rect(0, 0, fb.Width, fb.Height), gfx.RGB(0, 0, 0)) // a blank screen for the program
	}
	if !held {
		s.con = startScreen()
		if s.reply != nil {
			s.con.SetReply(s.reply)
		}
	}
}

// registerFB0 makes the framebuffer /dev/fb0.
func registerFB0(dev *devfs.FS, s *screenOut) error {
	m := bga.Current()
	f := m.Format
	mode := fbdev.Mode{Phys: m.Phys, Width: m.Width, Height: m.Height, PitchBytes: m.Pitch, BitsPerPixel: m.BPP,
		Red: fbdev.Channel{Offset: f.Red.Pos, Length: f.Red.Size}, Green: fbdev.Channel{Offset: f.Green.Pos, Length: f.Green.Size},
		Blue: fbdev.Channel{Offset: f.Blue.Pos, Length: f.Blue.Size}}
	return dev.Register("fb0", fbdev.New(mode, s.hold), 0o660)
}

// inputHooks are what the input drivers feed (driver.Env.Scancodes, Mouse
// and Tablet).
type inputHooks struct {
	scancodes func(byte) bool
	mouse     func(dx, dy, wheel int, buttons uint8)
	tablet    func(driver.TabletInfo) func(typ, code uint16, value int32)
	inputs    *inputs // W40-S03: gamepads and uinput devices
}

// registerInput makes the input devices, /dev/input/event0 (the keyboard),
// event1 (the mouse) and mice (W14-S02), and event2 (an absolute pointer,
// W22-S05) when its driver finds one; since W40-S03 /dev/uinput and the
// registry of devices that come and go (inputs.go).
func registerInput(dev *devfs.FS, boot time.Time) inputHooks {
	clock := func() time.Duration { return time.Since(boot) }
	kbd, mice := evdev.New(clock), evdev.NewMice()
	mouse := evdev.NewMouse(clock, mice)
	dev.Register("input/event0", kbd, 0o660)
	dev.Register("input/event1", mouse, 0o660)
	dev.Register("input/mice", mice, 0o660)
	screen := func() (int, int) { m := bga.Current(); return m.Width, m.Height }
	tablet := func(ti driver.TabletInfo) func(typ, code uint16, value int32) {
		t := evdev.NewTablet(clock, ti.Name, [2]int32{ti.XMin, ti.XMax}, [2]int32{ti.YMin, ti.YMax}, mice, screen)
		dev.Register("input/event2", t, 0o660)
		return t.Feed
	}
	in := newInputs(dev, clock)
	dev.Register("uinput", evdev.NewUInput(in, clock), 0o660)
	return inputHooks{kbd.Feed, mouse.Feed, tablet, in}
}
