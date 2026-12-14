package procfs

// procnet.go - /proc/net (W44-S04): the files whose text is a network
// namespace's: if_inet6, the IPv6 addresses Java lists its network
// interfaces from, and since W48-S05 dev and the tcp, tcp6, udp and udp6
// tables (.NET's IPGlobalProperties). As /proc/sys/net (net.go), procfs only names them, with
// empty contents; kernel/proc opens each through the caller's namespace
// (proc/procnet.go). On Linux /proc/net is a link to self/net; here it is
// a directory, which reads the same. Never formats a namespace's addresses.
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S04).

import (
	"io/fs"
	"slices"

	"burrow/kernel/fsattr"
)

const inoProcNet = inoSys + 200 // net/ and its files

// ProcNetFiles are /proc/net's files, by name.
var ProcNetFiles = []string{"if_inet6", "dev", "tcp", "tcp6", "udp", "udp6"} // W48-S05: dev and the socket tables

// procNetNode is net/ or one of its files.
func (f *FS) procNetNode(rest []string) (node, error) {
	switch {
	case len(rest) == 0:
		return f.dir("net", fsattr.Attr{Ino: inoProcNet}, func() []string { return ProcNetFiles }), nil
	case len(rest) == 1:
		if i := slices.Index(ProcNetFiles, rest[0]); i >= 0 {
			return f.file(rest[0], fileMode, fsattr.Attr{Ino: uint64(inoProcNet + 1 + i)}, func() []byte { return nil }), nil
		}
	}
	return node{}, fs.ErrNotExist
}
