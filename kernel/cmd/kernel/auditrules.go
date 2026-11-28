//go:build burrow

package main

// auditrules.go - the rules the boot loads (W37-S06): /etc/audit/
// audit.rules on the tree (the ext2 root's, else the initrd's), each line
// as auditctl -R would send it through /dev/audit, so each change is a
// config record in the log. A line the kernel refuses is named with its
// number and skipped; the rest still load (a typo must not leave a
// machine with no record). Ids are numbers: the kernel reads no
// /etc/passwd (auditctl turns names into numbers; the boot does not).
// Never runs before the store, so the records
// of the load are kept. Docs: docs/04-plan/waves/WAVE-37-audit.md.

import (
	"io/fs"
	"strings"

	"burrow/kernel/audit"
)

const auditRulesFile = "etc/audit/audit.rules"

// loadAuditRules applies /etc/audit/audit.rules, if there is one.
func (k *kernel) loadAuditRules() {
	b, err := fs.ReadFile(k.fs, auditRulesFile)
	if err != nil {
		return
	}
	log := k.log.With("audit")
	dev := audit.Device{L: k.audit}
	bad := 0
	for n, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if _, err := dev.Write([]byte(line)); err != nil {
			log.Warnf("/%s:%d: %q refused (%v)", auditRulesFile, n+1, line, err)
			bad++
		}
	}
	log.Infof("%d rules from /%s, %d refused, enabled %d", k.audit.Rules(), auditRulesFile, bad, k.audit.Enabled())
}
