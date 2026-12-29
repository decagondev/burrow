//go:build burrow

package main

// ntfsvolumes.go - NTFS volumes, Windows' own (W56-S04): read only, and
// after all others. A PC has several (its recovery volumes too), and none
// may take /mnt from a stick, so the largest gets /mnt when nothing else
// did and the rest wait for mount -t ntfs. Their names never decide where
// they go. Never opens one for writing: the disk is handed over as a reader.
// Docs: docs/04-plan/waves/WAVE-56-everyday-pieces.md (S04).

import (
	"errors"
	"io/fs"
	"sort"

	"burrow/kernel/block"
	"burrow/kernel/fs/ntfs"
	"burrow/kernel/klog"
)

// openNTFS mounts an NTFS volume.
func openNTFS(d block.Device) (volume, error) {
	f, err := ntfs.Mount(block.ReaderAt(block.NewCache(d, ext2CacheBytes))) // file records are 1 KiB each
	if err != nil {
		return volume{}, err
	}
	mode := "read-only"
	if f.Unclean() {
		mode += ", not shut down cleanly by Windows: its last changes may be missing"
	}
	return volume{fsys: f, label: f.Label, mode: mode, kind: "ntfs", shown: "NTFS"}, nil
}

// takeNTFS splits off the NTFS volumes, the largest first.
func takeNTFS(all []namedDisk) (others, windows []namedDisk) {
	for _, v := range all {
		if ntfs.Probe(block.ReaderAt(v.dev)) {
			windows = append(windows, v)
		} else {
			others = append(others, v)
		}
	}
	sort.SliceStable(windows, func(i, j int) bool { return windows[i].dev.Sectors() > windows[j].dev.Sectors() })
	return others, windows
}

func (k *kernel) mountNTFS(log *klog.Logger, windows []namedDisk) {
	const point = "mnt"
	log = log.With("ntfs")
	for _, d := range windows {
		v, err := openVolume(d.dev)
		if err != nil {
			log.Warnf("%s: %v", d.name, err)
			continue
		}
		k.useCache(v)
		holdVolume(d.name, v)
		switch err := k.fs.Mount(point, v.fsys, v.kind); {
		case errors.Is(err, fs.ErrExist):
			log.Infof("%s: NTFS volume %q not mounted: /%s is taken (mount -t ntfs /dev/%s does it)", d.name, v.label, point, d.name)
		case err != nil:
			log.Errorf("%s: mount /%s: %v", d.name, point, err)
		default:
			k.nameSource(point, d.name)
			log.Infof("%s: NTFS volume %q mounted at /%s (%s)", d.name, v.label, point, v.mode)
		}
	}
}
