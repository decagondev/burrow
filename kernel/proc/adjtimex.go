package proc

// adjtimex.go - adjtimex and clock_adjtime(CLOCK_REALTIME) (W50-S01), which
// busybox ntpd calls at every update and dies without. Burrow keeps the
// NTP values a caller sets (frequency, status, time constant, errors, TAI
// offset) and reads them back as Linux does, starting unsynchronised
// (STA_UNSYNC, so TIME_ERROR) until ntpd says otherwise. It has no kernel
// PLL: an offset to slew (ADJ_OFFSET, ADJ_OFFSET_SINGLESHOT) is applied at
// once as a step, which ntpd only asks for when the offset is small, and
// ADJ_SETOFFSET steps as on Linux; the frequency is kept but never applied
// (the TSC keeps the clock). Changing anything needs CAP_SYS_TIME; reading
// does not. Never moves a clock that counts from boot.
// Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S01), POSIX_COVERAGE.md.

import (
	"encoding/binary"
	"sync"
	"syscall"
	"time"
)

const (
	adjOffset     = 0x0001
	adjFrequency  = 0x0002
	adjMaxError   = 0x0004
	adjEstError   = 0x0008
	adjStatus     = 0x0010
	adjTimeConst  = 0x0020
	adjTAI        = 0x0080
	adjSetOffset  = 0x0100
	adjMicro      = 0x1000
	adjNano       = 0x2000
	adjTick       = 0x4000
	adjSingleShot = 0x8000 // with adjOffset: ADJ_OFFSET_SINGLESHOT; 0xa001 is the read-only SS_READ

	staUnsync = 0x0040
	staNano   = 0x2000
	staRO     = 0xff00 // the status bits a caller cannot set (STA_PPSSIGNAL..STA_CLK)

	timeOK    = 0
	timeError = 5

	timexLen     = 208
	tickUsec     = 10000     // USER_HZ 100
	toleranceNTP = 500 << 16 // MAXFREQ, 500 ppm in scaled ppm
	maxFreq      = 500 << 16 // the frequency a caller may set, either way
	clockAdjtime = 305       // clock_adjtime's number
	readOnlySS   = 0xa001    // ADJ_OFFSET_SS_READ
	maxError0    = 16000000  // NTP_PHASE_LIMIT, as Linux starts
)

var ntp = struct {
	sync.Mutex
	freq, maxError, estError, constant int64
	status                             int32
	tai                                int32
}{maxError: maxError0, estError: maxError0, constant: 2, status: staUnsync}

// timex field offsets (struct timex on x86-64)
const (
	txModes     = 0
	txOffset    = 8
	txFreq      = 16
	txMaxError  = 24
	txEstError  = 32
	txStatus    = 40
	txConstant  = 48
	txPrecision = 56
	txTolerance = 64
	txTime      = 72
	txTick      = 88
	txTAI       = 160
)

func i64(b []byte, off int) int64      { return int64(binary.LittleEndian.Uint64(b[off:])) }
func put64(b []byte, off int, v int64) { binary.LittleEndian.PutUint64(b[off:], uint64(v)) }

// adjtime applies the timex at va for p and writes the state back.
func (p *Process) adjtime(va uint64) int64 {
	b := make([]byte, timexLen)
	if err := p.mem.CopyIn(va, b); err != nil {
		return errno(err)
	}
	modes := binary.LittleEndian.Uint32(b[txModes:])
	if modes != 0 && modes != readOnlySS {
		if c := p.Cred(); !c.capable(capSysTime) {
			return -int64(syscall.EPERM)
		}
	}
	if e := p.adjApply(modes, b); e != 0 {
		return e
	}
	ntp.Lock()
	nano := ntp.status&staNano != 0
	for i := range b {
		b[i] = 0
	}
	put64(b, txFreq, ntp.freq)
	put64(b, txMaxError, ntp.maxError)
	put64(b, txEstError, ntp.estError)
	binary.LittleEndian.PutUint32(b[txStatus:], uint32(ntp.status))
	put64(b, txConstant, ntp.constant)
	put64(b, txPrecision, 1)
	put64(b, txTolerance, toleranceNTP)
	put64(b, txTick, tickUsec)
	binary.LittleEndian.PutUint32(b[txTAI:], uint32(ntp.tai))
	state := int64(timeOK)
	if ntp.status&staUnsync != 0 {
		state = timeError
	}
	ntp.Unlock()
	now := time.Now()
	put64(b, txTime, now.Unix())
	if nano {
		put64(b, txTime+8, int64(now.Nanosecond()))
	} else {
		put64(b, txTime+8, int64(now.Nanosecond()/1000))
	}
	if err := p.mem.CopyOut(va, b); err != nil {
		return errno(err)
	}
	return state
}

// adjApply sets what modes name; offsets are applied as steps.
func (p *Process) adjApply(modes uint32, b []byte) int64 {
	if modes == 0 || modes == readOnlySS {
		return 0
	}
	if modes&adjTick != 0 && i64(b, txTick) != tickUsec {
		return -int64(syscall.EINVAL) // the tick is fixed
	}
	if modes&adjSetOffset != 0 {
		sec, part := i64(b, txTime), i64(b, txTime+8)
		unit := int64(time.Microsecond)
		if modes&adjNano != 0 {
			unit = 1
		}
		if part < 0 || part*unit >= int64(time.Second) {
			return -int64(syscall.EINVAL)
		}
		if e := p.moveClock(time.Now().Add(time.Duration(sec)*time.Second + time.Duration(part*unit))); e != 0 {
			return e
		}
	}
	ntp.Lock()
	defer ntp.Unlock()
	if modes&adjStatus != 0 {
		ntp.status = ntp.status&staRO | int32(binary.LittleEndian.Uint32(b[txStatus:]))&^staRO
	}
	if modes&adjNano != 0 {
		ntp.status |= staNano
	}
	if modes&adjMicro != 0 {
		ntp.status &^= staNano
	}
	if modes&adjFrequency != 0 {
		ntp.freq = min(max(i64(b, txFreq), -maxFreq), maxFreq)
	}
	if modes&adjMaxError != 0 {
		ntp.maxError = i64(b, txMaxError)
	}
	if modes&adjEstError != 0 {
		ntp.estError = i64(b, txEstError)
	}
	if modes&adjTimeConst != 0 {
		ntp.constant = min(max(i64(b, txConstant), 0), 10)
	}
	if modes&adjTAI != 0 && i64(b, txConstant) >= 0 {
		ntp.tai = int32(i64(b, txConstant)) // Linux takes the TAI offset from the constant field
	}
	if modes&adjOffset != 0 {
		off := i64(b, txOffset)
		unit := time.Microsecond // a single shot is always in microseconds, as adjtime(3)'s
		if modes&adjSingleShot == 0 && ntp.status&staNano != 0 {
			unit = time.Nanosecond
		}
		if off != 0 {
			ntp.Unlock()
			e := p.moveClock(time.Now().Add(time.Duration(off) * unit))
			ntp.Lock()
			return e
		}
	}
	return 0
}

// adjtimex(buf).
func sysAdjtimexFn(p *Process, a [6]uint64) (int64, bool) { return ok(p.adjtime(a[0])) }

// clock_adjtime(clock, buf): only CLOCK_REALTIME can be adjusted.
func sysClockAdjtimeFn(p *Process, a [6]uint64) (int64, bool) {
	if a[0] != clockRealtime {
		return ok(-int64(syscall.EINVAL))
	}
	return ok(p.adjtime(a[1]))
}

func init() {
	table[159] = sysAdjtimexFn
	table[clockAdjtime] = sysClockAdjtimeFn
}
