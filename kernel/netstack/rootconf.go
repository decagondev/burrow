package netstack

// rootconf.go - the root's /etc/net.conf beside the initrd's (W59-S03,
// BUG-0314): the network starts with the initrd's file, since the disks
// are found later, and the root's counts once the root is there. Never
// applies anything: cmd/kernel/netroot.go does. Docs:
// docs/04-plan/waves/WAVE-59-loose-ends.md.

import (
	"bytes"
	"reflect"
)

// RootConfigs are the cards the root's net.conf sets, nil when it has
// nothing to say: only comments, or the settings of the initrd's file,
// which every root made before W59 carries and which are QEMU's (they
// would undo an image made for DHCP).
func RootConfigs(root, initrd []byte) (map[string]Config, error) {
	cs, err := ParseConfigs(bytes.NewReader(root))
	if err != nil || len(cs) == 0 {
		return nil, err
	}
	if was, err := ParseConfigs(bytes.NewReader(initrd)); err == nil && reflect.DeepEqual(cs, was) {
		return nil, nil
	}
	return cs, nil
}
