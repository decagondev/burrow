package display

// plane.go - the part of a pipe that reads the picture. Its registers count
// together from the next picture on once the address is written, so the
// address always goes last.

// plane is its registers.
type plane struct{ ctl, stride, size, offset, surface uint32 }

func readPlane(r Regs, gen Generation, n int) plane {
	p := plane{ctl: r.R32(ofPipe(regPlane, n)), stride: r.R32(ofPipe(regStride, n)), offset: r.R32(ofPipe(regOffset, n)), surface: r.R32(ofPipe(regSurface, n))}
	if gen == Gen9 {
		p.size = r.R32(ofPipe(regSize, n))
	}
	return p
}

func (p plane) write(r Regs, gen Generation, n int) {
	r.W32(ofPipe(regStride, n), p.stride)
	r.W32(ofPipe(regOffset, n), p.offset)
	if gen == Gen9 {
		r.W32(ofPipe(regSize, n), p.size)
	}
	r.W32(ofPipe(regPlane, n), p.ctl) // at once if the plane was off, so late
	r.W32(ofPipe(regSurface, n), p.surface)
}

// shows says whether the plane shows c: from c's first byte on, row by row.
func (p plane) shows(gen Generation, c Picture) bool {
	stride, x, y := int(p.stride), int(p.offset&0xFFFF), int(p.offset>>16)
	tiled, turned := p.ctl&tiled7 != 0, p.ctl&rotated7 != 0
	if gen == Gen9 {
		stride *= strideUnit
		tiled, turned = p.ctl&tiledMask9 != 0, p.ctl&(packed9|rotatedMask9) != 0
	}
	at := uint64(p.surface&surfaceMask) + uint64(y*c.Pitch+x*pixelBytes)
	return !tiled && !turned && stride == c.Pitch && at == uint64(c.At)
}

const pixelBytes = 4

// view is how a program's picture is shown.
type view struct {
	at            uint32 // the address of its page's first byte
	x, y          int    // where the part shown starts
	pitch         int
	tiled         bool
	width, height int
}

// with is p showing v: the firmware's choice of colours stays.
func (p plane) with(gen Generation, v view) plane {
	if gen == Gen9 {
		p.ctl = p.ctl&^(formatMask9|tiledMask9|alphaMask9) | formatXRGB9 | enable
		p.stride = uint32(v.pitch / strideUnit)
		if v.tiled {
			p.ctl |= tiledX9
			p.stride = uint32(v.pitch / strideTiled)
		}
		p.size = uint32(v.height-1)<<16 | uint32(v.width-1)
	} else {
		p.ctl = p.ctl&^(formatMask7|tiled7) | formatBGRX7 | enable
		if v.tiled {
			p.ctl |= tiled7
		}
		p.stride = uint32(v.pitch)
	}
	p.offset, p.surface = uint32(v.y)<<16|uint32(v.x), v.at
	return p
}

// dark is p showing nothing: black, and the monitor stays awake.
func (p plane) dark() plane {
	p.ctl &^= enable
	p.surface = 0
	return p
}
