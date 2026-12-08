package proc

// rmdirdot.go - rmdir(2) and unlinkat(AT_REMOVEDIR) of a path whose last
// component is "." or "..": EINVAL and ENOTEMPTY, as Linux answers before
// it resolves anything. Burrow resolved the path first, so rmdir(".")
// removed the (empty) current directory itself, and OpenJDK's
// java/io/File/Basic, which calls new File(".").delete() expecting it to
// fail, then could not create its files (W45-S04). Never removes anything.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S04).

import (
	"strings"
	"syscall"
)

// rmdirDot is the error for a removal of a directory named by nameVA when
// its last component is "." or "..", else 0.
func (p *Process) rmdirDot(nameVA uint64) int64 {
	name, err := p.mem.CString(nameVA, 4096)
	if err != nil {
		return 0 // the lookup reports it
	}
	name = strings.TrimRight(name, "/")
	last := name[strings.LastIndexByte(name, '/')+1:]
	switch last {
	case ".":
		return -int64(syscall.EINVAL)
	case "..":
		return -int64(syscall.ENOTEMPTY)
	}
	return 0
}
