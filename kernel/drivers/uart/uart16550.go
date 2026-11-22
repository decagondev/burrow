// Package uart drives a 16550-compatible serial port.
//
// It is the Go twin of common/serial.c. Same hardware, same register
// sequence - compare them side by side while learning.
package uart

import "burrow/kernel/hal"

const (
	COM1 uint16 = 0x3F8

	regData = 0
	regIER  = 1
	regFCR  = 2
	regLCR  = 3
	regMCR  = 4
	regLSR  = 5
	regSCR  = 7 // scratch: a UART keeps what is written (BUG-0071's probe)

	lsrDataReady = 0x01
	lsrTHREmpty  = 0x20

	ierRXAvailable = 0x01
	mcrDTRRTS      = 0x03
	mcrOut2        = 0x08 // gates the UART's interrupt onto the ISA bus

	COM1IRQ = 4

	scratchProbe = 0xA5
	spinLimit    = 1_000_000 // LSR reads before a stuck transmitter is given up (BUG-0071)
)

// UART is safe to use from one goroutine at a time; wrap it with a mutex
// (see klog) when several goroutines log.
type UART struct {
	io   hal.PortIO
	base uint16
	dead bool // no UART answered, or its transmitter stuck: writes are dropped
}

// New does not touch hardware; call Init for that (keeps construction cheap
// and testable).
func New(io hal.PortIO, base uint16) *UART { return &UART{io: io, base: base} }

// Init programs 115200 8N1 with FIFOs enabled and interrupts off, after
// checking a UART is there (its scratch register keeps a byte, as Linux's
// 8250 probe checks); most PCs have no serial port (BUG-0071).
func (u *UART) Init() {
	u.io.Out8(u.base+regSCR, scratchProbe)
	if u.io.In8(u.base+regSCR) != scratchProbe || u.io.In8(u.base+regLSR) == 0xFF {
		u.dead = true
		return
	}
	u.dead = false
	u.io.Out8(u.base+regIER, 0x00)
	u.io.Out8(u.base+regLCR, 0x80)  // DLAB on
	u.io.Out8(u.base+regData, 0x01) // divisor 1 -> 115200
	u.io.Out8(u.base+regIER, 0x00)
	u.io.Out8(u.base+regLCR, 0x03) // 8N1
	u.io.Out8(u.base+regFCR, 0xC7)
	u.io.Out8(u.base+regMCR, mcrDTRRTS)
}

// Present reports whether Init found a UART and no write has timed out.
func (u *UART) Present() bool { return !u.dead }

// EnableRX turns on the "received data available" interrupt.
func (u *UART) EnableRX() {
	u.io.Out8(u.base+regMCR, mcrDTRRTS|mcrOut2)
	u.io.Out8(u.base+regIER, ierRXAvailable)
}

// TryRead returns the next received byte, if one is waiting (it never blocks).
func (u *UART) TryRead() (byte, bool) {
	if u.dead || u.io.In8(u.base+regLSR)&lsrDataReady == 0 {
		return 0, false
	}
	return u.io.In8(u.base + regData), true
}

// WriteByte sends one byte, translating '\n' to "\r\n" for terminals.
func (u *UART) WriteByte(c byte) error {
	if c == '\n' {
		u.put('\r')
	}
	u.put(c)
	return nil
}

func (u *UART) put(c byte) {
	if u.dead {
		return
	}
	for spins := 0; u.io.In8(u.base+regLSR)&lsrTHREmpty == 0; spins++ {
		if spins == spinLimit {
			u.dead = true // never wait on it again
			return
		}
	}
	u.io.Out8(u.base+regData, c)
}

// Write makes UART an io.Writer, so fmt.Fprintf / log can target it.
func (u *UART) Write(p []byte) (int, error) {
	for _, c := range p {
		_ = u.WriteByte(c)
	}
	return len(p), nil
}
