//go:build burrow

// Package amd64 holds the real hardware implementations of hal interfaces.
// Built ONLY with -tags burrow (the on-target kernel). Host tests never see
// it, which is exactly why the host tests can run without a VM.
package amd64

import "unsafe"

// Implemented in portio_amd64.s. Valid only at CPL 0 (or with IOPL set).
func inb(port uint16) uint8
func outb(port uint16, v uint8)
func inl(port uint16) uint32
func outl(port uint16, v uint32)
func inw(port uint16) uint16
func outw(port uint16, v uint16)
func insw(port uint16, dst *byte, words int)
func outsw(port uint16, src *byte, words int)

// Ports is the real hal.PortIO, hal.PortIO16 and hal.PortIO32.
type Ports struct{}

func (Ports) In8(port uint16) uint8       { return inb(port) }
func (Ports) Out8(port uint16, v uint8)   { outb(port, v) }
func (Ports) In32(port uint16) uint32     { return inl(port) }
func (Ports) Out32(port uint16, v uint32) { outl(port, v) }
func (Ports) In16(port uint16) uint16     { return inw(port) }
func (Ports) Out16(port uint16, v uint16) { outw(port, v) }

// InWords and OutWords are hal.PortIOString (REP INSW / REP OUTSW).
func (Ports) InWords(port uint16, dst []byte) {
	if len(dst) >= 2 {
		prefault(dst)
		insw(port, &dst[0], len(dst)/2)
	}
}

// prefault writes a byte on every page of b before a REP INSW fills it
// (BUG-0055). The Go kernel's memory is demand-zero (BUG-0012), so a fresh
// buffer's pages are not mapped yet; under KVM a page fault in the middle
// of a REP INSW from QEMU's emulated disk lost the words already taken from
// the device, so the first read into a new buffer came back wrong. TCG
// restarted the instruction at the word it reached, which hid it.
func prefault(b []byte) {
	const pageBytes = 4096
	for i := 0; i < len(b); {
		b[i] = 0
		i += pageBytes - int(uintptr(unsafe.Pointer(&b[i]))%pageBytes)
	}
	b[len(b)-1] = 0
}

func (Ports) OutWords(port uint16, src []byte) {
	if len(src) >= 2 {
		prefaultRead(src)
		outsw(port, &src[0], len(src)/2)
	}
}

// prefaultSink keeps prefaultRead's loads from being optimised away.
var prefaultSink byte

// prefaultRead reads a byte on every page of b before a REP OUTSW sends it
// (BUG-0055): a buffer never written is not mapped yet either.
func prefaultRead(b []byte) {
	const pageBytes = 4096
	var sum byte
	for i := 0; i < len(b); {
		sum += b[i]
		i += pageBytes - int(uintptr(unsafe.Pointer(&b[i]))%pageBytes)
	}
	prefaultSink = sum + b[len(b)-1]
}
