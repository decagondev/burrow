//go:build burrow

package main

// diskbench_small.go - the cost of one disk command (W47-S03): after the
// 64 MiB runs, diskbench writes and reads 4 KiB at a time, one command
// waiting for the last, and flushes, and logs each one's mean time; on a
// virtio disk it also logs where the time went (virtioblk's steps) and
// does it again with the driver polling the used ring, so the interrupt
// path's share shows. Only on the scratch disk diskbench= names; it
// destroys what is there. Docs: WAVE-47-ext2-speed.md (S03).

import (
	"slices"
	"time"

	"burrow/kernel/block"
	"burrow/kernel/drivers/virtioblk"
	"burrow/kernel/klog"
)

const (
	smallBytes = 4096
	smallCount = 500 // of each: writes, reads
	flushCount = 100
	// a loop stops early after this long (an IDE command takes milliseconds,
	// BUG-0066), so the boot stays inside disk-bench's timeout
	smallLoopMax = 10 * time.Second
)

func benchSmall(log *klog.Logger, name string, w block.Writer) error {
	vd, isVirtio := virtioblk.ByName(name)
	modes := []string{"irq"}
	if isVirtio {
		modes = append(modes, "poll")
	}
	for _, mode := range modes {
		if isVirtio {
			vd.SetPolling(mode == "poll")
			vd.ResetSteps()
		}
		r, err := smallRuns(w)
		if isVirtio {
			vd.SetPolling(false)
		}
		if err != nil {
			return err
		}
		log.Infof("%s %s: one command at a time: 4 KiB write %.1f us (%d), 4 KiB read %.1f us (%d), flush %.1f us (%d)",
			name, mode, us(r.wr, r.nw), r.nw, us(r.rd, r.nr), r.nr, us(r.fl, r.nf), r.nf)
		each := r.each
		slices.Sort(each)
		at := func(f float64) float64 { return us(each[int(f*float64(len(each)-1))], 1) }
		log.Infof("%s %s: each command: p10 %.1f us, p50 %.1f us, p90 %.1f us, p99 %.1f us, max %.1f us",
			name, mode, at(0.1), at(0.5), at(0.9), at(0.99), at(1))
		if isVirtio {
			st := vd.Steps()
			n := int(st.Count)
			log.Infof("%s %s: steps of %d commands: submit %.1f us, device %.1f us, wake %.1f us",
				name, mode, n, us(st.Submit, n), us(st.Device, n), us(st.Wake, n))
		}
	}
	return nil
}

// smallResult is each loop's time and count, and every command's own time.
type smallResult struct {
	wr, rd, fl time.Duration
	nw, nr, nf int
	each       []time.Duration
}

// smallRuns times up to smallCount 4 KiB writes, as many reads (of what
// was written) and flushCount flushes, each loop at most smallLoopMax.
func smallRuns(w block.Writer) (r smallResult, err error) {
	buf := make([]byte, smallBytes)
	per := uint64(smallBytes / w.SectorSize())
	timed := func(n int, op func(i int) error) (time.Duration, int, error) {
		start := time.Now()
		i := 0
		for ; i < n && time.Since(start) < smallLoopMax; i++ {
			t := time.Now()
			if err := op(i); err != nil {
				return 0, i, err
			}
			r.each = append(r.each, time.Since(t))
		}
		return time.Since(start), i, nil
	}
	if r.wr, r.nw, err = timed(smallCount, func(i int) error {
		buf[0] = byte(i)
		return w.WriteSectors(uint64(i)*per, buf)
	}); err != nil {
		return
	}
	if r.rd, r.nr, err = timed(r.nw, func(i int) error { return w.ReadSectors(uint64(i)*per, buf) }); err != nil {
		return
	}
	r.fl, r.nf, err = timed(flushCount, func(int) error { return w.Flush() })
	return
}

func us(t time.Duration, n int) float64 {
	if n == 0 {
		return 0
	}
	return float64(t.Microseconds()) / float64(n)
}
