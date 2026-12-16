// write.go - setting the CMOS clock (W50-S01), for /dev/rtc0's
// RTC_SET_TIME and so busybox `hwclock -w`: status B's SET bit holds the
// clock still while the registers are written, in the form (BCD or binary,
// 12- or 24-hour) status B already says, and the century too. The time is
// always UTC, as Read takes it. Never touches another register, and never
// changes the wall clock: that is clock_settime's, as on Linux.
// Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S01); Linux's
// mc146818_set_time.
package rtc

import (
	"fmt"
	"time"

	"burrow/kernel/hal"
)

const statusSet = 0x80 // B: hold the clock while it is being set

func toBCD(v int) byte { return byte(v/10<<4 | v%10) }

// encode is decode's inverse: t's fields in the form statusB names.
func encode(t time.Time, statusB byte) (fields, error) {
	t = t.UTC()
	if t.Year() < 1900 || t.Year() > 9999 {
		return fields{}, fmt.Errorf("cmos: year %d out of range", t.Year())
	}
	hour, pm := t.Hour(), false
	if statusB&status24h == 0 { // 12-hour: 0 is 12 AM, 12 is 12 PM
		pm = hour >= 12
		if hour %= 12; hour == 0 {
			hour = 12
		}
	}
	v := [7]int{t.Second(), t.Minute(), hour, t.Day(), int(t.Month()), t.Year() % 100, t.Year() / 100}
	var f fields
	for i, n := range v {
		f[i] = byte(n)
		if statusB&statusBinary == 0 {
			f[i] = toBCD(n)
		}
	}
	if pm {
		f[2] |= hourPM
	}
	return f, nil
}

func setReg(io hal.PortIO, r, v byte) {
	io.Out8(portIndex, r)
	io.Out8(portData, v)
}

// Write sets the CMOS clock to t (taken as UTC).
func Write(io hal.PortIO, t time.Time) error {
	b := reg(io, regStatusB)
	f, err := encode(t, b)
	if err != nil {
		return err
	}
	setReg(io, regStatusB, b|statusSet)
	for i, r := range fieldRegs {
		setReg(io, r, f[i])
	}
	setReg(io, regStatusB, b&^statusSet)
	return nil
}
