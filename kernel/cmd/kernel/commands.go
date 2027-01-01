//go:build burrow

package main

import (
	"fmt"
	"io"
	"runtime"
	"time"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/console"
	"burrow/kernel/drivers/i915"
	"burrow/kernel/drivers/pci"
	"burrow/kernel/proc"
)

const mib = 1 << 20

// addCommands gives the console the commands that need the kernel's state.
func addCommands(con *console.Console, k *kernel) {
	log := k.log.With("console")
	for _, cmd := range console.FileCommands(k.fs) {
		con.Add(cmd)
	}
	con.Add(console.Command{Name: "ps", Help: "list processes",
		Run: func(_ []string, out io.Writer) {
			fmt.Fprintln(out, "  PID  PPID  PGID STATE    COMMAND")
			for _, p := range k.procs.Processes() {
				fmt.Fprintf(out, "%5d %5d %5d %-8s %s\n", p.PID, p.PPID, p.PGID, p.State, p.Path)
			}
		}})
	con.Add(console.Command{Name: "sh", Help: "start the shell (/bin/sh) on this terminal; exit returns here",
		Run: func(args []string, out io.Writer) { runProgram(k, append([]string{"/bin/sh"}, args...), out) }})
	con.Add(console.Command{Name: "run", Help: "run <program> [args]: start a user program and wait for it",
		Run: func(args []string, out io.Writer) { runProgram(k, args, out) }})
	con.Add(console.Command{Name: "disks", Help: "list block devices",
		Run: func(_ []string, out io.Writer) { listDisks(out) }})
	con.Add(console.Command{Name: "modules", Help: "list the loader's boot modules",
		Run: func(_ []string, out io.Writer) { io.WriteString(out, listModules(k.modules)) }})
	con.Add(console.Command{Name: "lspci", Help: "list PCI functions found at boot",
		Run: func(_ []string, out io.Writer) {
			for _, d := range pci.Devices() {
				fmt.Fprintln(out, d)
			}
		}})
	con.Add(console.Command{Name: "irqs", Help: "interrupt lines: each ISA line's route, then the PCI drivers' lines",
		Run: func(_ []string, out io.Writer) { listIRQs(k, out) }})
	con.Add(console.Command{Name: "dmesg", Help: "the kernel log's last lines (BUG-0077)",
		Run: func(_ []string, out io.Writer) { writeDmesg(out) }})
	con.Add(console.Command{Name: "hw", Help: "the hardware report: firmware, CPUs, PCI functions and their drivers, USB, disks, mounts",
		Run: func(_ []string, out io.Writer) { io.WriteString(out, k.hwReport()) }})
	con.Add(console.Command{Name: "gputest", Help: "try Intel's graphics chip: numbers written, stray writes, endless work (W61-S06)",
		Run: func(_ []string, out io.Writer) { testGPU(out) }})
	con.Add(console.Command{Name: "net", Help: "network interfaces, addresses, routes and counters",
		Run: func(_ []string, out io.Writer) {
			if k.net == nil {
				fmt.Fprintln(out, "no network")
				return
			}
			k.net.Show(out)
		}})
	con.Add(console.Command{Name: "uptime", Help: "time since the Go kernel started",
		Run: func(_ []string, out io.Writer) {
			fmt.Fprintf(out, "up %v\n", time.Since(k.boot).Round(time.Millisecond))
		}})
	con.Add(console.Command{Name: "mem", Help: "Go heap and GC numbers",
		Run: func(_ []string, out io.Writer) {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			fmt.Fprintf(out, "heap %d MiB in use, %d MiB from the nucleus, %d GC cycles, %d goroutines\n",
				m.HeapInuse/mib, m.Sys/mib, m.NumGC, runtime.NumGoroutine())
		}})
	con.Add(console.Command{Name: "reboot", Help: "reboot [register|cf9|kbc|triple]: restart the machine, trying each way from the one named (W28-S04)",
		Run: func(args []string, out io.Writer) { k.reboot(args, out) }})
	con.Add(console.Command{Name: "poweroff", Help: "turn the machine off",
		Run: func(_ []string, out io.Writer) {
			k.procs.RecordPower(proc.RebootPowerOff) // BUG-0309
			k.drainAudit()
			log.Infof("poweroff") // before the sync: the boot log's last line (W51-S03)
			k.syncNow()           // R-11: ext2's metadata waits in memory
			k.serial.Flush()
			amd64.DebugExit(0x10)
			fmt.Fprintln(out, "no debug-exit device here (make run-go): quit QEMU with Ctrl-A X")
		}})
}

// testGPU runs the chip's own test (drivers/i915/test.go).
func testGPU(out io.Writer) {
	g := i915.Current()
	switch {
	case g == nil:
		fmt.Fprintln(out, "gputest: no Intel chip this kernel drives")
	case g.Test(out):
		fmt.Fprintln(out, "gputest: every check passed")
	}
}
