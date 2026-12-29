package ntfs

// link.go - reparse points that are links: Windows' symbolic links and
// junctions, and WSL's links. Other kinds are files to be refused (file.go)
// or plain ones. Never follows a link itself: walk (ntfs.go) does.

import (
	"strings"
	"syscall"
)

func isLinkTag(tag uint32) bool {
	return tag == tagSymlink || tag == tagJunction || tag == tagLXSymlink
}

// linkTarget is where a link leads, as a Unix path: a relative one as it
// is, one with a drive letter as "/C:/Users", which is nowhere unless
// someone makes it so.
func (f *FS) linkTarget(e *dirent) (string, error) {
	m, err := f.meta(e.ref)
	if err != nil {
		return "", err
	}
	s, err := f.stream(m.attrs, typeReparse, "")
	if err != nil {
		return "", err
	}
	const header, maxReparse = 8, 16 << 10 // NTFS's own cap
	if s == nil || s.size < header || s.size > maxReparse+header {
		return "", damaged("a link without a target")
	}
	b := make([]byte, s.size)
	if err := s.readFull(b, 0); err != nil {
		return "", err
	}
	tag := le.Uint32(b)
	b = b[header:]
	if tag == tagLXSymlink {
		if len(b) < 4 {
			return "", damaged("a link without a target")
		}
		return string(b[4:]), nil
	}
	names := 8 // a junction's; a symbolic link has four bytes of flags more
	if tag == tagSymlink {
		names = 12
	}
	if len(b) < names {
		return "", damaged("a link without a target")
	}
	at, n := int(le.Uint16(b)), int(le.Uint16(b[2:])) // the substitute name
	if names+at+n > len(b) || n == 0 {
		return "", damaged("a link's target is outside it")
	}
	t := strings.ReplaceAll(decodeName(b[names+at:][:n]), `\`, "/")
	if rest, nt := strings.CutPrefix(t, "/??/"); nt {
		t = "/" + strings.TrimSuffix(rest, "/")
	}
	return t, nil
}

// ReadLink is where the link at name leads.
func (f *FS) ReadLink(name string) (string, error) {
	e, err := f.walk(name, false)
	if err == nil && !e.isLink() {
		err = syscall.EINVAL
	}
	target := ""
	if err == nil {
		target, err = f.linkTarget(e)
	}
	if err != nil {
		return "", pathErr("readlink", name, err)
	}
	return target, nil
}
