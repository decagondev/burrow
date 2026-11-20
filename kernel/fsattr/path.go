package fsattr

// path.go - ValidPath (W29-S03, BUG-0046): io/fs's rule for a path, but
// a name may be any bytes except '/' and NUL, as on Linux: fs.ValidPath also
// asks for UTF-8, so a file named with a byte like 0xff (CPython's
// os.fsencode of an undecodable name, test_os's Pep383Tests) could not be
// made on memfs or ext2. FAT keeps names in UTF-16 and stays with
// fs.ValidPath; so do devfs and procfs, whose names Burrow makes.

import "strings"

// ValidPath is fs.ValidPath without the UTF-8 rule: unrooted,
// slash-separated, no empty, "." or ".." element (except "." itself), no
// NUL.
func ValidPath(name string) bool {
	if name == "." {
		return true
	}
	if strings.IndexByte(name, 0) >= 0 {
		return false
	}
	for {
		i := strings.IndexByte(name, '/')
		elem := name
		if i >= 0 {
			elem = name[:i]
		}
		if elem == "" || elem == "." || elem == ".." {
			return false
		}
		if i < 0 {
			return true
		}
		name = name[i+1:]
	}
}
