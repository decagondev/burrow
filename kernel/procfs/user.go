package procfs

// user.go - /proc/sys/user/max_user_namespaces (W41-S08): how many user
// namespaces may exist, read by rootless podman before it starts and
// written by root (0 refuses every new one). Its mode is 0644 and root's,
// so only root writes it: a user namespace's root has no name for the
// file's owner and so no DAC override (kernel/proc's checks). Never
// counts namespaces itself. Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S08).

import (
	"io/fs"
	"strconv"
	"strings"

	"burrow/kernel/fsattr"
)

// UserNSLimiter is a Source that keeps the limit.
type UserNSLimiter interface {
	MaxUserNamespaces() int64
	SetMaxUserNamespaces(n int64)
}

const (
	inoUser        = inoSys + 60 // sys/user/
	inoMaxUserNS   = inoUser + 1
	maxUserNSPath  = "sys/user/max_user_namespaces"
	maxUserNSLimit = 1 << 31 // Linux's INT_MAX bound
)

// userNode is sys/user/ or its file.
func (f *FS) userNode(rest []string) (node, error) {
	switch {
	case len(rest) == 0:
		return f.dir("user", fsattr.Attr{Ino: inoUser}, func() []string { return []string{"max_user_namespaces"} }), nil
	case len(rest) == 1 && rest[0] == "max_user_namespaces":
		return f.file("max_user_namespaces", 0o644, fsattr.Attr{Ino: inoMaxUserNS}, func() []byte {
			var n int64
			if l, ok := f.src.(UserNSLimiter); ok {
				n = l.MaxUserNamespaces()
			}
			return []byte(strconv.FormatInt(n, 10) + "\n")
		}), nil
	}
	return node{}, fs.ErrNotExist
}

// writeMaxUserNS takes a count from 0 to 2^31-1 ("" is the open's
// truncation, before the value comes).
func (f *FS) writeMaxUserNS(data []byte) error {
	v := strings.TrimSpace(string(data))
	if v == "" {
		return nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 || n >= maxUserNSLimit {
		return &fs.PathError{Op: "write", Path: maxUserNSPath, Err: fs.ErrInvalid}
	}
	if l, ok := f.src.(UserNSLimiter); ok {
		l.SetMaxUserNamespaces(n)
	}
	return nil
}
