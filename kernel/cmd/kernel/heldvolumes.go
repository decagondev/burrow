//go:build burrow

package main

// heldvolumes.go - the file system open on each volume (W39-S01, BUG-0286).
// A volume is opened once: two instances on one disk would each overwrite
// the other's metadata. Mounting one that is open, by the boot or by an
// earlier mount(2), whether or not it is still mounted, gives the same file
// system again, as Linux gives the same superblock. A stick plugged in
// later always has a name of its own (drivers/xhci), so a name is one disk
// for the whole boot. Never closes a file system: files may be open on one
// that is mounted nowhere.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0286).

import (
	"sync"

	"burrow/kernel/klog"
)

var heldVolumes = struct {
	sync.Mutex
	byName map[string]volume
}{byName: map[string]volume{}}

// holdVolume notes that the volume called name is open as vol.
func holdVolume(name string, vol volume) {
	heldVolumes.Lock()
	defer heldVolumes.Unlock()
	heldVolumes.byName[name] = vol
}

// sharedVolume is v's file system: the one open on it, or a new one, which
// must pass accept to be kept.
func (k *kernel) sharedVolume(v namedDisk, accept func(volume) error) (volume, error) {
	heldVolumes.Lock()
	defer heldVolumes.Unlock()
	if vol, ok := heldVolumes.byName[v.name]; ok {
		return vol, accept(vol)
	}
	vol, err := openVolume(v.dev)
	if err == nil {
		err = accept(vol)
	}
	if err != nil {
		return volume{}, err
	}
	vol.logReplay(k.log.With("ext2"), v.name)
	k.useCache(vol)
	heldVolumes.byName[v.name] = vol
	return vol, nil
}

// logReplay says what the volume's journal held (W57-S02).
func (v volume) logReplay(log *klog.Logger, name string) {
	if v.replayed != "" {
		log.Infof("%s: %s volume %q was %s", name, v.shown, v.label, v.replayed)
	}
	if v.noJournal != nil {
		log.Warnf("%s: %s volume %q is read-only: %v", name, v.shown, v.label, v.noJournal)
	}
	if v.noFlush {
		log.Warnf("%s: the disk takes no flush command: if it keeps writes in a cache of its own, a power cut can lose synced files", name)
	}
}
