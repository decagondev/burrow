package i915

// mmio.go - BAR 0 as Regs, and memory the chip writes behind the
// compiler's back: one load or store each, never torn or left out.

import (
	"sync/atomic"
	"unsafe"
)

// MMIO is Regs over mapped device memory.
type MMIO []byte

func (m MMIO) R32(off uint32) uint32 { return loadWord(m[off:]) }
func (m MMIO) W32(off, v uint32)     { storeWord(m[off:], v) }

func (m MMIO) W64(off uint32, v uint64) {
	atomic.StoreUint64((*uint64)(unsafe.Pointer(&m[off : off+8][0])), v)
}

func loadWord(b []byte) uint32     { return atomic.LoadUint32((*uint32)(unsafe.Pointer(&b[:4][0]))) }
func storeWord(b []byte, v uint32) { atomic.StoreUint32((*uint32)(unsafe.Pointer(&b[:4][0])), v) }
