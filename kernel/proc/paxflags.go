package proc

// paxflags.go - a program may be exempt from W^X (wx.go) by an extended
// attribute instead of an ELF note: user.pax.flags holding "m", PaX's and
// grsecurity's mark for "no MPROTECT restrictions", as paxctl-ng and
// setfattr write it (W45-S04). OpenJDK's jlink links a run-time image from
// the JDK's own files and refuses any whose bytes changed, and the note
// S01 added to the JDK's launchers changed them; the attribute leaves them
// as Temurin shipped them. Whoever may set a file's user.* attributes may
// rewrite it too, so this trusts no one more than the note does. Only an
// "m" counts; "M" (restrictions on) and anything else change nothing.
// Docs: docs/06-guides/SANDBOXING.md, ADR-0016.

import (
	"io/fs"
	"strings"
)

const paxFlagsAttr = "user.pax.flags"

// xattrReader is a file tree whose files' extended attributes can be read
// (vfs.VFS).
type xattrReader interface {
	Xattr(name, attr string) ([]byte, error)
}

// paxNoMprotect says whether the program at name in files is marked "m".
func paxNoMprotect(files fs.FS, name string) bool {
	x, ok := files.(xattrReader)
	if !ok {
		return false
	}
	v, err := x.Xattr(strings.TrimPrefix(name, "/"), paxFlagsAttr) // execve passes "/"+path
	return err == nil && strings.ContainsRune(string(v), 'm')
}
