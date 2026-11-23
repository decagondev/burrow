//go:build burrow

package main

// bootreport.go - why a boot has no /bin/login, on the screen (BUG-0077).
// The usb-all stick's root holds /bin/login; when no disk with that root is
// found (a USB controller that finds nothing, a missing driver), the login
// never starts, and on a PC without a serial port and without a working
// keyboard nothing said why. The console now prints the log's warnings and
// its USB and disk lines (kept by klog.Ring) and the hardware report's USB,
// disk and mount sections; dmesg prints the whole kept log any time.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0077), REAL_HARDWARE.md.

import (
	"fmt"
	"io"
	"io/fs"
	"strings"
)

// bootLogLines is the kernel log kept since boot (main sets it).
var bootLogLines func() []string

// reportLines bounds what the missing-login report prints from the log,
// so it and the hardware sections fit a 1024x768 screen in a photo or two.
const reportLines = 24

// loginMissing says whether /bin/login is on no disk at all.
func loginMissing(k *kernel) bool {
	_, err := fs.Stat(k.fs, "bin/login")
	return err != nil
}

// telling is a log line worth showing when the root was not found.
func telling(line string) bool {
	if strings.Contains(line, "WARN:") || strings.Contains(line, "ERROR:") {
		return true
	}
	for _, tag := range []string{"[xhci]", "[usb]", "[ahci]", "[nvme]", "[ata]", "[virtioblk]", "[block]", "[ext2]", "[fat]", "[disks]"} {
		if strings.HasPrefix(line, tag) {
			return true
		}
	}
	return false
}

// writeBootTrouble is the missing-login report.
func writeBootTrouble(k *kernel, out io.Writer) {
	fmt.Fprintln(out, "login: /bin/login is on no disk: the root was not found. What the drivers said:")
	var keep []string
	if bootLogLines != nil {
		for _, l := range bootLogLines() {
			if telling(l) {
				keep = append(keep, l)
			}
		}
	}
	if len(keep) > reportLines {
		keep = keep[len(keep)-reportLines:]
	}
	for _, l := range keep {
		fmt.Fprintln(out, " ", l)
	}
	report := k.hwReport()
	if i := strings.Index(report, "usb:\n"); i >= 0 {
		if j := strings.Index(report, "interrupts:\n"); j > i {
			report = report[i:j]
		}
	}
	io.WriteString(out, report)
	fmt.Fprintln(out, "(dmesg prints the whole log, hw the whole report, once a keyboard works)")
}

// writeDmesg prints every log line kept.
func writeDmesg(out io.Writer) {
	if bootLogLines == nil {
		return
	}
	for _, l := range bootLogLines() {
		fmt.Fprintln(out, l)
	}
}
