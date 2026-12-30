package proc

// sigavx.go - the AVX registers in a signal frame (BUG-0320). A handler is
// ordinary code: a string function in it uses ymm registers or ends with
// vzeroupper, and until W58 the frame kept only the FXSAVE part, so the
// upper halves of what the signal interrupted were the handler's after it.
// The frame is Linux's: the XSAVE header and the AVX part follow the FXSAVE
// area, whose last 48 bytes (struct _fpx_sw_bytes) say so and how long it
// is, with a second magic word after the end. rt_sigreturn believes a frame
// only when both are there (a program may have written its own) and clears
// the AVX state otherwise, as Linux does. Never touches the FXSAVE part,
// which travels in Regs. Docs: docs/02-architecture/POSIX_COVERAGE.md.

import "encoding/binary"

const (
	fxSwReserved = 464 // in the FXSAVE area: magic1, extended size, components, size
	fpxMagic1    = 0x46505853
	fpxMagic2    = 0x46505845
	fpxAreaSize  = fxSize + XStateBytes
	xstateAVX    = 1 << 2 // the header's XSTATE_BV

	ucFPXState  = 1 // uc_flags: the state is there; ss is saved and may be restored
	ucSigSS     = 2
	ucStrictSS  = 4
	xstateKept  = 7 // x87, SSE and AVX
	fpxFullSize = fpxAreaSize + 4
)

// avxState is t's XSAVE header and AVX part, or nil where there is no AVX.
func (t *Thread) avxState() []byte {
	xs, has := t.p.sys.nu.(XStater)
	if !has {
		return nil
	}
	var b [XStateBytes]byte
	if _, err := xs.XState(t.nt, &b, false); err != nil {
		return nil // -ENODEV: a CPU without AVX
	}
	return b[:]
}

// setAVXState puts back what popFrame read (nil: the frame had none, and
// the registers' upper halves become 0).
func (t *Thread) setAVXState(avx []byte) {
	xs, has := t.p.sys.nu.(XStater)
	if !has {
		return
	}
	var b [XStateBytes]byte
	if avx != nil {
		copy(b[:], avx)
	}
	xs.XState(t.nt, &b, true) // -ENODEV without AVX: there is nothing to put back
}

// fpState is the frame's floating-point area for r and avx, and uc_flags.
func fpState(r *Regs, avx []byte) ([]byte, uint64) {
	if avx == nil {
		return r.FX[:], ucSigSS | ucStrictSS
	}
	le := binary.LittleEndian
	b := make([]byte, fpxFullSize)
	copy(b, r.FX[:])
	sw := b[fxSwReserved:]
	le.PutUint32(sw[0:], fpxMagic1)
	le.PutUint32(sw[4:], fpxFullSize)
	le.PutUint64(sw[8:], xstateKept)
	le.PutUint32(sw[16:], fpxAreaSize)
	copy(b[fxSize:], avx)
	le.PutUint32(b[fpxAreaSize:], fpxMagic2)
	return b, ucFPXState | ucSigSS | ucStrictSS
}

// readAVX is the AVX part behind the FXSAVE area fx, which was read from
// va, or nil when the frame does not say it has one.
func (p *Process) readAVX(va uint64, fx []byte) ([]byte, error) {
	le := binary.LittleEndian
	sw := append([]byte(nil), fx[fxSwReserved:]...)
	clear(fx[fxSwReserved:]) // the frame's words, not the thread's registers
	if le.Uint32(sw[0:]) != fpxMagic1 || le.Uint32(sw[4:]) != fpxFullSize || le.Uint32(sw[16:]) != fpxAreaSize {
		return nil, nil
	}
	b := make([]byte, XStateBytes+4)
	if err := p.mem.CopyIn(va+fxSize, b); err != nil {
		return nil, err
	}
	if le.Uint32(b[XStateBytes:]) != fpxMagic2 {
		return nil, nil
	}
	return b[:XStateBytes], nil
}
