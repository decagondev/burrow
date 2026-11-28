//go:build burrow

// reseed.go - kernel/random's seed from the CPU at boot and again every
// minute (W37-S01). It logs which source the boot seed came from, and
// warns when it was TSC jitter alone; it never stops the boot over it.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.
package main

import (
	"time"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/klog"
	"burrow/kernel/random"
)

const reseedEvery = time.Minute

func seedRandom(log *klog.Logger) {
	seed, source := amd64.Entropy()
	random.Kernel.Mix(seed[:])
	if source == "TSC jitter" {
		log.Warnf("seeded from TSC jitter alone (the CPU has neither RDSEED nor RDRAND): not fit for keys")
	} else {
		log.Infof("seeded from %s, ChaCha20 with fast key erasure", source)
	}
	go func() {
		for range time.Tick(reseedEvery) {
			seed, _ := amd64.Entropy()
			random.Kernel.Mix(seed[:])
		}
	}()
}
