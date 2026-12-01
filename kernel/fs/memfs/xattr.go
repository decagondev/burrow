package memfs

// xattr.go - extended attributes in memory (W41-S02, fsattr.Xattrer): a
// map on the node, so /tmp and the initrd answer the calls as Linux's
// tmpfs does (the initrd's tree, frozen, has none and refuses a change
// with EROFS). Any namespace is kept; which a caller may use is
// kernel/proc's to decide. A final link is never followed. Hard links
// share the node, so its attributes. Docs: WAVE-41-oci-podman.md (S02).

import (
	"io/fs"
	"slices"
	"sort"
	"syscall"
	"time"

	"burrow/kernel/fsattr"
)

// Xattr is name's attribute attr.
func (f *FS) Xattr(name, attr string) ([]byte, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	n, err := f.xattrNode("getxattr", name)
	if err != nil {
		return nil, err
	}
	v, ok := n.xattrs[attr]
	if !ok {
		return nil, &fs.PathError{Op: "getxattr", Path: name, Err: syscall.ENODATA}
	}
	return slices.Clone(v), nil
}

// Xattrs is the names of name's attributes, sorted.
func (f *FS) Xattrs(name string) ([]string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	n, err := f.xattrNode("listxattr", name)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(n.xattrs))
	for k := range n.xattrs {
		out = append(out, k)
	}
	sort.Strings(out)
	return out, nil
}

// SetXattr sets name's attribute attr; how is 0, fsattr.XattrCreate or
// fsattr.XattrReplace.
func (f *FS) SetXattr(name, attr string, value []byte, how int) error {
	return f.changeXattr("setxattr", name, func(n *node) error {
		_, had := n.xattrs[attr]
		switch {
		case had && how == fsattr.XattrCreate:
			return syscall.EEXIST
		case !had && how == fsattr.XattrReplace:
			return syscall.ENODATA
		}
		if n.xattrs == nil {
			n.xattrs = map[string][]byte{}
		}
		n.xattrs[attr] = slices.Clone(value)
		return nil
	})
}

// RemoveXattr removes name's attribute attr.
func (f *FS) RemoveXattr(name, attr string) error {
	return f.changeXattr("removexattr", name, func(n *node) error {
		if _, had := n.xattrs[attr]; !had {
			return syscall.ENODATA
		}
		delete(n.xattrs, attr)
		return nil
	})
}

func (f *FS) xattrNode(op, name string) (*node, error) {
	if !fsattr.ValidPath(name) {
		return nil, &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	n, ok := f.lookup(name)
	if !ok {
		return nil, &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
	}
	return n, nil
}

func (f *FS) changeXattr(op, name string, fn func(*node) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readOnly {
		return &fs.PathError{Op: op, Path: name, Err: syscall.EROFS}
	}
	n, err := f.xattrNode(op, name)
	if err != nil {
		return err
	}
	if err := fn(n); err != nil {
		return &fs.PathError{Op: op, Path: name, Err: err}
	}
	n.ctime = time.Now()
	return nil
}
