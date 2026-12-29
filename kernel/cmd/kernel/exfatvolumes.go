//go:build burrow

package main

// exfatvolumes.go - opening an exFAT volume (W56-S03; out of disks.go in
// W57-S02). Never puts a write-back cache under it. Docs:
// docs/04-plan/waves/WAVE-56-everyday-pieces.md.

import (
	"io"

	"burrow/kernel/block"
	"burrow/kernel/fs/exfat"
)

// openExfat mounts an exFAT volume. Its writes go straight to the disk:
// their order is what a cut in the power leaves whole.
func openExfat(d block.Device, r io.ReaderAt) (volume, error) {
	var f *exfat.FS
	var err error
	if w, isW := d.(block.Writer); isW {
		f, err = exfat.MountRW(fatDisk{r, block.WriterAt(w), w})
	} else {
		f, err = exfat.Mount(r)
	}
	if err != nil {
		return volume{}, err
	}
	mode := "read-write"
	if f.ReadOnly() {
		mode = "read-only"
	}
	if f.Unclean() {
		mode += ", not unmounted cleanly last time: fsck.exfat can check it"
	}
	return volume{fsys: f, label: f.Label, mode: mode, kind: "exfat", shown: "exFAT"}, nil
}
