package block

// stats.go - what each registered disk has done (W47-S01), counted as
// Linux's block layer counts it for /sys/block/<disk>/stat and
// /proc/diskstats: commands, 512-byte sectors and milliseconds for reads,
// writes and flushes, the commands in flight, the time the disk was busy.
// Register wraps every disk in a counter that keeps the interfaces this
// package names (Writer, Removable, Modeled). Never blocks a command on
// anything but its own atomics. Docs: docs/04-plan/waves/WAVE-47-ext2-speed.md.

import (
	"sync/atomic"
	"time"
)

// Stats is one disk's counters; times are in nanoseconds.
type Stats struct {
	ReadIOs, ReadSectors, ReadNs    uint64
	WriteIOs, WriteSectors, WriteNs uint64
	FlushIOs, FlushNs               uint64
	InFlight                        uint64
	BusyNs, QueueNs                 uint64 // time with a command in flight; sum of all commands' times
}

type counters struct {
	readIOs, readSectors, readNs    atomic.Uint64
	writeIOs, writeSectors, writeNs atomic.Uint64
	flushIOs, flushNs               atomic.Uint64
	inFlight                        atomic.Int64
	busyNs, queueNs                 atomic.Uint64
}

// start notes a command beginning; the func it returns ends it.
func (c *counters) start(ios, sectors, ns *atomic.Uint64, nSectors uint64) func() {
	t0 := time.Now()
	first := c.inFlight.Add(1) == 1
	return func() {
		d := uint64(time.Since(t0))
		c.inFlight.Add(-1)
		ios.Add(1)
		if sectors != nil {
			sectors.Add(nSectors)
		}
		ns.Add(d)
		c.queueNs.Add(d)
		if first {
			c.busyNs.Add(d)
		}
	}
}

func (c *counters) snapshot() Stats {
	return Stats{
		ReadIOs: c.readIOs.Load(), ReadSectors: c.readSectors.Load(), ReadNs: c.readNs.Load(),
		WriteIOs: c.writeIOs.Load(), WriteSectors: c.writeSectors.Load(), WriteNs: c.writeNs.Load(),
		FlushIOs: c.flushIOs.Load(), FlushNs: c.flushNs.Load(),
		InFlight: uint64(max(0, c.inFlight.Load())),
		BusyNs:   c.busyNs.Load(), QueueNs: c.queueNs.Load(),
	}
}

// counted is a registered disk that cannot be written.
type counted struct {
	Device
	c counters
}

func (d *counted) ReadSectors(lba uint64, buf []byte) error {
	defer d.c.start(&d.c.readIOs, &d.c.readSectors, &d.c.readNs, uint64(len(buf))/512)()
	return d.Device.ReadSectors(lba, buf)
}

func (d *counted) Removable() bool {
	r, ok := d.Device.(Removable)
	return ok && r.Removable()
}

func (d *counted) ModelName() string {
	if m, ok := d.Device.(Modeled); ok {
		return m.ModelName()
	}
	return ""
}

// Unwrap is the driver's own disk.
func (d *counted) Unwrap() Device { return d.Device }

// countedW is a registered disk that can be written.
type countedW struct {
	counted
	w Writer
}

func (d *countedW) WriteSectors(lba uint64, buf []byte) error {
	defer d.c.start(&d.c.writeIOs, &d.c.writeSectors, &d.c.writeNs, uint64(len(buf))/512)()
	return d.w.WriteSectors(lba, buf)
}

func (d *countedW) Flush() error {
	defer d.c.start(&d.c.flushIOs, nil, &d.c.flushNs, 0)()
	return d.w.Flush()
}

func count(d Device) Device {
	if w, ok := d.(Writer); ok {
		return &countedW{counted: counted{Device: d}, w: w}
	}
	return &counted{Device: d}
}

// StatsOf is a registered disk's counters; false for a disk Register did
// not wrap.
func StatsOf(d Device) (Stats, bool) {
	switch c := d.(type) {
	case *counted:
		return c.c.snapshot(), true
	case *countedW:
		return c.c.snapshot(), true
	}
	return Stats{}, false
}

func ms(ns uint64) uint64 { return ns / uint64(time.Millisecond) }

// Fields are the 17 numbers of Linux's stat file in its order: reads,
// merges, sectors, ms; writes, merges, sectors, ms; in flight, busy ms,
// queue ms; discards (four, none here); flushes and their ms.
func (s Stats) Fields() []uint64 {
	return []uint64{s.ReadIOs, 0, s.ReadSectors, ms(s.ReadNs),
		s.WriteIOs, 0, s.WriteSectors, ms(s.WriteNs),
		s.InFlight, ms(s.BusyNs), ms(s.QueueNs),
		0, 0, 0, 0, s.FlushIOs, ms(s.FlushNs)}
}
