package procfs

// random.go - sys/kernel/random/ (W52-S02; Qt reads boot_id and treats its
// absence as an error): boot_id, a version 4 UUID made once per boot, and
// uuid, a new one each time the file is opened, as Linux's are, from the
// kernel's random source. uuid opens by name but is not listed, unlike
// Linux's: a file whose bytes differ at each open fails testing/fstest,
// which every file system here passes. Never blocks.
// Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S02).

import (
	"fmt"
	"io/fs"
	"sync"

	"burrow/kernel/fsattr"
	"burrow/kernel/random"
)

const (
	inoRandom = inoSys + 80 // sys/kernel/random/
	inoBootID = inoRandom + 1
	inoUUID   = inoRandom + 2
)

var (
	bootIDOnce sync.Once
	bootID     string
)

// newUUID is a random (version 4, variant 1) UUID in Linux's text form.
func newUUID() string {
	var b [16]byte
	random.Kernel.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// randomNode is sys/kernel/random/ or one of its files.
func (f *FS) randomNode(rest []string) (node, error) {
	switch {
	case len(rest) == 0:
		return f.dir("random", fsattr.Attr{Ino: inoRandom}, func() []string { return []string{"boot_id"} }), nil
	case len(rest) == 1 && rest[0] == "boot_id":
		bootIDOnce.Do(func() { bootID = newUUID() })
		return f.file("boot_id", fileMode, fsattr.Attr{Ino: inoBootID}, func() []byte { return []byte(bootID + "\n") }), nil
	case len(rest) == 1 && rest[0] == "uuid":
		return f.file("uuid", fileMode, fsattr.Attr{Ino: inoUUID}, func() []byte { return []byte(newUUID() + "\n") }), nil
	}
	return node{}, fs.ErrNotExist
}
