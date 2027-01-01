package devfs

// numbers.go - the device numbers Linux gives Burrow's devices (W41-S05):
// st_rdev of /dev/null is 1:3 on Burrow as on Linux, so a program that
// checks a node by its number (the runtime spec's validation, which an OCI
// container's default devices must pass; ls -l) finds what it expects.
// Burrow opens a device by its devfs name, never by number: the numbers
// only describe. A device with no Linux number has 0:0.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S05).

import (
	"strconv"
	"strings"

	"burrow/kernel/fsattr"
)

var fixedNumbers = map[string][2]uint32{
	"null": {1, 3}, "zero": {1, 5}, "full": {1, 7}, "random": {1, 8}, "urandom": {1, 9},
	"tty": {5, 0}, "console": {5, 1}, "ptmx": {5, 2}, "tty0": {4, 0}, "tty1": {4, 1},
	"fb0": {29, 0}, "dsp": {14, 3}, "dsp1": {14, 19}, "input/mice": {13, 63}, "uinput": {10, 223}, "net/tun": {10, 200},
}

// numberOf is the dev_t of the device called name.
func numberOf(name string) uint64 {
	if n, ok := fixedNumbers[name]; ok {
		return fsattr.Mkdev(n[0], n[1])
	}
	for prefix, first := range map[string][2]uint32{"input/event": {13, 64}, "input/js": {13, 0}, "video": {81, 0}, "dri/card": {226, 0}, "dri/renderD": {226, 0}} {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			if i, err := strconv.Atoi(rest); err == nil && i >= 0 {
				return fsattr.Mkdev(first[0], first[1]+uint32(i))
			}
		}
	}
	return 0
}
