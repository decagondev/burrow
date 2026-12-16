//go:build burrow

package main

// serialtee.go - the console's text on COM1, the ring and the boot log
// (BUG-0221). Every byte a program writes to the console also goes out on
// the serial line, which drains at a few KB/s under nested KVM. A
// full-screen program redrawing on the screen (btop: 5 KB every half
// second) then waited for COM1 at every write, seconds a frame. While the
// screen console shows the alternate screen (?1049h: btop, nvim, tmux,
// less) the serial copy takes what fits in the queue and leaves the rest
// out, and says so once the program leaves it; the ring and the boot log
// still get every byte, and nothing else ever drops a byte: markers and
// results (Node's nt: lines) are never written on the alternate screen.
// Kernel log lines go through the logger as before and always wait.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0221).

import (
	"fmt"
	"io"
	"sync/atomic"

	"burrow/kernel/drivers/uart"
	"burrow/kernel/klog"
)

type consoleSerial struct {
	log     *klog.Logger
	serial  *uart.Queue
	rest    io.Writer                   // the ring and the boot log
	alt     atomic.Pointer[func() bool] // the screen console's OnAltScreen, once it exists
	skipped int                         // bytes left out since the alternate screen showed
}

func (c *consoleSerial) Write(p []byte) (int, error) {
	c.log.Do(func() {
		c.rest.Write(p)
		if f := c.alt.Load(); f != nil && (*f)() {
			c.skipped += len(p) - c.serial.TryWrite(p)
			return
		}
		if c.skipped > 0 {
			fmt.Fprintf(c.serial, "\n[console] %d bytes of a full-screen program left out of the serial copy\n", c.skipped)
			c.skipped = 0
		}
		c.serial.Write(p)
	})
	return len(p), nil
}
