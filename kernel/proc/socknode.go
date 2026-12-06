package proc

// socknode.go - BUG-0155: a named Unix socket is bound to its node, not to
// the path it was bound at, as Linux binds it to the inode: the table key of
// a path name is the node's file system and inode number, so a socket
// renamed into place (HotSpot's attach listener binds <path>.tmp, listens
// and renames it), reached through a hard link, through /proc/<pid>/root or
// from another view of the tree (chroot, pivot_root, a jail) is the same
// socket. A file system whose nodes have no inode number keeps the path as
// the key. Abstract names are their own keys. Must never give two nodes one
// key.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0155).

import (
	"fmt"
	"io/fs"
	"reflect"

	"burrow/kernel/vfs"
)

// nodeKey is the table key of the socket node at rel (an io/fs path the
// caller resolved), or rel itself when the node has no identity.
func (p *Process) nodeKey(rel string) string {
	if rel == "" || rel[0] == 0 {
		return rel
	}
	tree, ok := p.files().(interface{ FSOf(string) fs.FS })
	if !ok {
		return rel
	}
	info, err := fs.Stat(p.files(), rel)
	if err != nil {
		return rel
	}
	a, ok := vfs.AttrOf(info)
	if !ok || a.Ino == 0 {
		return rel
	}
	v := reflect.ValueOf(tree.FSOf(rel))
	switch v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.UnsafePointer:
		return fmt.Sprintf("\x01node:%x:%d", v.Pointer(), a.Ino)
	}
	return rel
}
