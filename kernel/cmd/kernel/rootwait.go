//go:build burrow

package main

// rootwait.go - the boot waits for its boot disk (BUG-0082). UEFI firmware
// loaded Burrow from a disk, so one must exist; a USB stick may attach only
// seconds after the drivers start (on a ThinkCentre E73 the boot stick came
// after the console was ready, so no root was mounted and /bin/login was
// missing). Like Linux's rootwait, the boot now waits up to bootDiskWait
// for it. QEMU's boot disks are there at once: no test waits.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0082), REAL_HARDWARE.md.

import (
	"time"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/block"
	"burrow/kernel/bootinfo"
	"burrow/kernel/klog"
)

const (
	bootDiskWait = 20 * time.Second
	bootDiskPoll = 250 * time.Millisecond
)

// bootedFromUEFI says the UEFI loader started Burrow (boot_info's RSDP is
// the firmware's; the BIOS path leaves it 0).
func bootedFromUEFI() bool {
	info, err := bootinfo.Parse(amd64.BootInfo())
	return err == nil && info.RSDP != 0
}

// waitForBootDisk returns at once when the boot disk is there or Burrow was
// not booted by UEFI; otherwise it waits for the disk, saying so.
func waitForBootDisk(log *klog.Logger) {
	if name, _ := bootDisk(); name != "" || !bootedFromUEFI() {
		return
	}
	log.Infof("waiting up to %v for the boot disk (a USB stick may still be attaching)", bootDiskWait)
	waited, ok := block.Await(func() bool { name, _ := bootDisk(); return name != "" }, bootDiskWait, bootDiskPoll)
	if ok {
		name, _ := bootDisk()
		log.Infof("boot disk %s after %v", name, waited.Round(time.Millisecond))
	}
}
