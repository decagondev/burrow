package fsattr

// owned.go - who owns the files of a mounted volume that keeps no owners
// (FAT, exFAT): Linux's mount options uid=, gid=, umask=, fmask= and dmask=
// (BUG-0289). A file system that can be mounted so is an Ownable; its As
// gives the same files, open once, seen with those owners. Never decides
// who may mount. Docs: docs/06-guides/UNIX.md.

import (
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"syscall"
)

// Owned is the owner and the permission bits taken away.
type Owned struct {
	UID, GID     uint32
	FMask, DMask fs.FileMode
}

// PlainOwned is how such a volume is seen without options: root's, 0755.
var PlainOwned = Owned{FMask: 0o022, DMask: 0o022}

// Ownable is a file system whose files can be shown as someone's.
type Ownable interface{ As(Owned) fs.FS }

// ParseOwned is o changed by mount's options; EINVAL for a value that is no
// number. Options it does not know are left alone.
func ParseOwned(data string, o Owned) (Owned, error) {
	for _, opt := range strings.Split(data, ",") {
		k, v, _ := strings.Cut(opt, "=")
		base := 10
		if strings.HasSuffix(k, "mask") {
			base = 8
		}
		n, err := strconv.ParseUint(v, base, 32)
		switch k {
		case "uid":
			o.UID = uint32(n)
		case "gid":
			o.GID = uint32(n)
		case "umask":
			o.FMask, o.DMask = fs.FileMode(n)&fs.ModePerm, fs.FileMode(n)&fs.ModePerm
		case "fmask":
			o.FMask = fs.FileMode(n) & fs.ModePerm
		case "dmask":
			o.DMask = fs.FileMode(n) & fs.ModePerm
		default:
			err = nil
		}
		if err != nil {
			return Owned{}, syscall.EINVAL
		}
	}
	return o, nil
}

// String is the options as /proc/mounts shows them.
func (o Owned) String() string {
	return fmt.Sprintf("uid=%d,gid=%d,fmask=%04o,dmask=%04o", o.UID, o.GID, o.FMask, o.DMask)
}

// Info is i as o shows it.
func (o Owned) Info(i fs.FileInfo) fs.FileInfo { return ownedInfo{i, o} }

type ownedInfo struct {
	fs.FileInfo
	o Owned
}

// Mode keeps the volume's read-only mark: no one may write such a file.
func (i ownedInfo) Mode() fs.FileMode {
	m, mask := i.FileInfo.Mode(), i.o.FMask
	if m.IsDir() {
		mask = i.o.DMask
	}
	perm := fs.ModePerm
	if m&0o200 == 0 {
		perm = 0o555
	}
	return m.Type() | perm&^mask
}

func (i ownedInfo) Sys() any {
	a, ok := Of(i.FileInfo)
	if !ok {
		a.Nlink = 1
	}
	a.UID, a.GID = i.o.UID, i.o.GID
	return a
}
