//go:build burrow

// auditstore.go - the audit record kept on the ext2 root (W37-S04): once
// the tree is up, /var/log/audit/audit.log is opened by the kernel itself
// (no daemon) and kernel/audit's store follows the ring into it, chained
// and append-only. kargs: audit=halt|block|fail-open (fail-open when not
// given) says what a failed write does; audit_size=<bytes> rotates
// (default 8 MiB, four old files kept). The verifier's key is
// /etc/audit/verifier.pub; without it the chain's key is written in the
// clear and the boot says so. A root that cannot hold the log (the
// initrd, FAT) keeps the record in memory alone. In halt mode the
// reason goes to the serial line and the screen, the tree is synced and
// the machine is turned off. Docs: docs/04-plan/waves/WAVE-37-audit.md.
package main

import (
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/audit"
	"burrow/kernel/random"
)

const (
	auditDir       = "var/log/audit"
	auditKeyFile   = "etc/audit/verifier.pub"
	auditSizeBytes = 8 << 20
	auditKeep      = 4
)

// startAuditStore opens the log and starts the store, or says why not.
func (k *kernel) startAuditStore(out interface{ Write([]byte) (int, error) }) {
	log := k.log.With("audit")
	mode, size := audit.FailOpen, int64(auditSizeBytes)
	for _, a := range os.Args[1:] {
		switch {
		case strings.HasPrefix(a, "audit="):
			m, ok := audit.ParseMode(a[len("audit="):])
			if !ok {
				log.Warnf("kargs %s: want halt, block or fail-open; fail-open", a)
			}
			mode = m
		case strings.HasPrefix(a, "audit_size="):
			if n, err := strconv.ParseInt(a[len("audit_size="):], 0, 64); err == nil && n > 0 {
				size = n
			}
		}
	}
	sink := &audit.FileSink{T: k.fs, Dir: auditDir, Keep: auditKeep}
	if err := sink.Open(); err != nil {
		log.Infof("no store: the root cannot hold /%s (%v); the record stays in memory", auditDir, err)
		return
	}
	pub := k.verifierKey()
	if pub == nil {
		log.Warnf("no /%s: the chain's key is written in the clear", auditKeyFile)
	}
	st := &audit.Store{L: k.audit, S: sink, Mode: mode, MaxBytes: size, Pub: pub, Rand: random.Kernel,
		Halt: func(reason string) { k.auditHalt(out, reason) },
		Warn: func(f string, a ...any) { log.Warnf(f, a...) }}
	sealed := "sealed"
	if pub == nil {
		sealed = "unsealed"
	}
	log.Infof("store: /%s/audit.log, append-only, %s, audit=%s, rotated at %d bytes", auditDir, sealed, mode, size)
	k.auditStore = st
	go func() {
		if err := st.Run(nil); err != nil {
			log.Errorf("store: %v", err)
		}
	}()
}

// verifierKey is /etc/audit/verifier.pub's 32 bytes, or nil.
func (k *kernel) verifierKey() []byte {
	b, err := fs.ReadFile(k.fs, auditKeyFile)
	if err != nil {
		return nil
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(key) != 32 {
		k.log.With("audit").Warnf("/%s is not 64 hex digits", auditKeyFile)
		return nil
	}
	return key
}

// auditHalt is audit=halt's end: the reason on every output, then off.
func (k *kernel) auditHalt(out interface{ Write([]byte) (int, error) }, reason string) {
	line := fmt.Sprintf("[audit] HALT: %s: audit=halt turns the machine off\n", reason)
	out.Write([]byte(line))
	k.log.With("power").Infof("poweroff (audit=halt)")
	k.syncNow() // not k.power: it would wait for this very store
	k.serial.Flush()
	amd64.DebugExit(0x10)
}
