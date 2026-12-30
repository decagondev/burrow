//go:build burrow

// power.go - what restarting and turning the machine off do (W28-S04), for
// reboot(2), PID 1's signals and the console's reboot: a restart goes to
// the nucleus's reset (the FADT's reset register, then port 0xCF9, the
// keyboard controller and a triple fault; the console may start further
// down the list, so each way can be tried on a real PC and in
// reboot-smoke); a power-off is the console's poweroff, the debug-exit
// device under a QEMU test, else ACPI's S5. The log line comes first, so a
// real machine's screen says which was asked for before it goes away.
// Never returns from a restart. Each way out flushes the serial queue
// first (W34-S04), so the log ends with the line that says why.
package main

import (
	"fmt"
	"io"
	"slices"
	"time"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/proc"
)

// auditDrain is how long a power-off waits for the audit store.
const auditDrain = 2 * time.Second

// resetWays names the ways to restart, in the order the nucleus tries them.
var resetWays = []string{"register", "cf9", "kbc", "triple"}

func (k *kernel) power(cmd uint32) {
	log := k.log.With("power")
	k.drainAudit()
	if cmd == proc.RebootRestart { // logged before the sync: the boot log's last line (W51-S03)
		log.Infof("reboot")
		k.syncNow() // R-11: ext2's metadata waits in memory
		k.serial.Flush()
		amd64.Reset(0)
		return
	}
	log.Infof("poweroff")
	k.syncNow()
	k.serial.Flush()
	amd64.DebugExit(0x10)
}

// drainAudit waits until the power record, and all before it, are on disk
// (W37-S04).
func (k *kernel) drainAudit() {
	if st := k.auditStore; st != nil && !st.Drain(auditDrain) {
		k.log.With("power").Warnf("the audit log is behind")
	}
}

// reboot is the console's reboot [way].
func (k *kernel) reboot(args []string, out io.Writer) {
	from := 0
	if len(args) > 0 {
		if from = slices.Index(resetWays, args[0]); from < 0 {
			fmt.Fprintf(out, "reboot: ways are %v\n", resetWays)
			return
		}
	}
	k.procs.RecordPower(proc.RebootRestart) // BUG-0309
	k.drainAudit()
	k.log.With("power").Infof("reboot from %s", resetWays[from])
	k.syncNow()
	k.serial.Flush()
	amd64.Reset(from)
}
