package fsattr

// xattr.go - the interface of a file system that keeps extended attributes
// (W41-S02: ext2 on the disk, memfs in memory; containers/storage and the
// overlay of S03 keep theirs there). Names are whole ("user.note"); which
// namespaces a caller may use, and the permission checks, are kernel/proc's
// (xattr.go). A file system never follows a final symbolic link here: the
// caller resolved the path already. Docs: WAVE-41-oci-podman.md (S02).

const (
	XattrCreate  = 1 // XATTR_CREATE: fail with EEXIST if the attribute is there
	XattrReplace = 2 // XATTR_REPLACE: fail with ENODATA if it is not

	XattrNameMax = 255   // XATTR_NAME_MAX, the longest name
	XattrSizeMax = 65536 // XATTR_SIZE_MAX, the largest value
)

// Xattrer keeps extended attributes. A missing attribute is
// syscall.ENODATA; one that does not fit is syscall.ENOSPC (or E2BIG
// beyond what the file system could ever hold); an immutable or
// append-only file refuses every change with EPERM.
type Xattrer interface {
	Xattr(name, attr string) ([]byte, error)
	Xattrs(name string) ([]string, error)
	SetXattr(name, attr string, value []byte, how int) error
	RemoveXattr(name, attr string) error
}
