package main

// hardening.go - kargs for programs' layout and W^X (W38-S05):
// norandmaps keeps the fixed layout for every program (benches, address
// comparisons), wx=off|log|enforce sets W^X's mode (default enforce).
// Never changes the Go kernel's own layout or memory.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S05).

import (
	"os"
	"strings"

	"burrow/kernel/klog"
	"burrow/kernel/proc"
)

// wxDefault is W^X's mode without kargs wx=.
const wxDefault = proc.WXEnforce

// hasKarg says whether word is one of the kargs.
func hasKarg(word string) bool {
	for _, a := range os.Args[1:] {
		if a == word {
			return true
		}
	}
	return false
}

// wxMode is kargs wx='s mode, or wxDefault.
func wxMode(log *klog.Logger) int {
	for _, a := range os.Args[1:] {
		if v, found := strings.CutPrefix(a, "wx="); found {
			if m, ok := proc.ParseWX(v); ok {
				return m
			}
			log.Warnf("kargs wx=%s: not off, log or enforce; %s", v, "enforce")
		}
	}
	return wxDefault
}
