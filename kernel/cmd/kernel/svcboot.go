//go:build burrow

package main

// svcboot.go - kargs svc (W38-S06): the boot starts /bin/svc daemon (the
// supervisor on the ext2 root, user/go/root/svc) before login, as root in
// a session of its own, and starts it again if it dies, after 1 s doubling
// to 30 s (back to 1 s once it ran a minute). A root without /bin/svc is
// one warning, never a loop. Never waits for svc: the console and login
// go on beside it.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S06).

import (
	"io/fs"
	"time"

	"burrow/kernel/klog"
)

const (
	svcProgram     = "bin/svc"
	svcBackoffMost = 30 * time.Second
	svcRanLong     = time.Minute
)

// superviseSvc keeps svc running for as long as the kernel does.
func superviseSvc(k *kernel, log *klog.Logger) {
	if _, err := fs.Stat(k.fs, svcProgram); err != nil {
		log.Warnf("kargs svc: no /%s on the root (%v)", svcProgram, err)
		return
	}
	backoff := time.Second
	for {
		started := time.Now()
		p, err := k.procs.Spawn(svcProgram, []string{"svc", "daemon"}, withEnv([]string{"PATH=/bin:/usr/bin:/sbin:/usr/sbin", "HOME=/root"}, k.env))
		if err != nil {
			log.Warnf("svc: %v", err)
		} else {
			log.Infof("svc: pid %d supervises /etc/svc", p.PID)
			status, reason := p.Wait()
			log.Warnf("svc: pid %d ended (status %d%s)", p.PID, status, map[bool]string{true: ", " + reason, false: ""}[reason != ""])
		}
		if time.Since(started) >= svcRanLong {
			backoff = time.Second
		}
		time.Sleep(backoff)
		backoff = min(2*backoff, svcBackoffMost)
	}
}
