//go:build burrow

package main

// bootlog.go - this boot's lines in /var/log/boot.log, five boots kept
// (W51-S03, E32.F05): the nucleus's lines first (nu_klog_read), then every
// Go kernel line, the file started once the data disks are mounted and
// written on by the syncer. Without a writable root, /tmp/boot.log. kargs
// bootlog=off keeps nothing. Never blocks a logger: klog.BootLog only
// appends in memory.
// Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S03).

import (
	"io"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/klog"
)

const (
	bootLogMaxBytes = 4 << 20
	bootLogKeep     = 5
	bootLogPath     = "var/log/boot.log"
)

// newBootLog is the in-memory log, or nil with kargs bootlog=off.
func newBootLog() (*klog.BootLog, io.Writer) {
	if hasKarg("bootlog=off") {
		return nil, io.Discard
	}
	b := klog.NewBootLog(bootLogMaxBytes)
	return b, b
}

// startBootLog writes the lines so far to the root's /var/log, else /tmp.
func (k *kernel) startBootLog(log *klog.Logger) {
	if k.bootLog == nil {
		log.Infof("off (kargs bootlog=off)")
		return
	}
	k.bootLog.Prepend(amd64.NucleusLog())
	k.fs.Mkdir("var") // there already, mostly
	k.fs.Mkdir("var/log")
	path := bootLogPath
	err := k.bootLog.Start(k.fs, path, bootLogKeep)
	if err != nil {
		path = "tmp/boot.log"
		err = k.bootLog.Start(k.fs, path, bootLogKeep)
	}
	if err != nil {
		log.Warnf("not written (%v); dmesg has the last lines", err)
		return
	}
	log.Infof("this boot's lines in /%s (%d boots kept)", path, bootLogKeep)
}

// flushBootLog writes the lines new since the last flush.
func (k *kernel) flushBootLog() {
	if k.bootLog == nil {
		return
	}
	if err := k.bootLog.Flush(); err != nil {
		k.log.With("bootlog").Warnf("flush: %v", err)
	}
}
