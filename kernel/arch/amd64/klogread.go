//go:build burrow

package amd64

// klogread.go - the nucleus's own lines (nu_klog_read, W51-S03), for the
// boot log's start. Never writes to the nucleus; reads until it has all.
// Docs: docs/02-architecture/NUCLEUS_ABI.md (0x1039).

import "unsafe"

const nrKlogRead = 0x1039

// NucleusLog is every line the nucleus has kept (up to its 32 KiB).
func NucleusLog() []byte {
	var out []byte
	buf := make([]byte, 4096)
	for {
		n, err := raw(nrKlogRead, uintptr(len(out)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if err != nil || n == 0 {
			return out
		}
		out = append(out, buf[:n]...)
	}
}
