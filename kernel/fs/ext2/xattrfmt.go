package ext2

// xattrfmt.go - the on-disk format of extended attributes (W41-S02), pure:
// a list of entries decoded from and encoded into a byte region, either an
// attribute block (a 32-byte header with magic, reference count and hash;
// values at offsets from the block's start) or an inode's space after
// i_extra_isize (a 4-byte magic; values at offsets from the first entry).
// Each entry is a name index (the namespace), the rest of the name, a value
// and a hash of both; entries are kept in Linux's order (index, name
// length, name) and values are laid out from the region's end, each padded
// to 4 bytes. Never trusts an offset or a length read from the disk.
// Docs: WAVE-41-oci-podman.md (S02); e2fsprogs' ext2_ext_attr.h and
// lib/ext2fs/ext_attr.c, Linux's fs/ext2/xattr.c.

import (
	"bytes"
	"errors"
	"sort"
	"strings"
)

const (
	xattrMagic      = 0xEA020000
	xattrHeaderSize = 32 // h_magic, h_refcount, h_blocks, h_hash, h_checksum, 3 reserved
	xhRefcount      = 4
	xhBlocks        = 8
	xhHash          = 12
	xattrEntryHead  = 16 // e_name_len, e_name_index, e_value_offs, e_value_inum, e_value_size, e_hash
	xeValueOffs     = 2
	xeValueInum     = 4
	xeValueSize     = 8
	xeHash          = 12
	xattrInodeMagic = 4 // the magic before an inode's first entry
)

var errBadXattr = errors.New("ext2: corrupt extended attributes")

// xattr is one attribute as stored: its namespace's index, the rest of
// its name, its value.
type xattr struct {
	index uint8
	name  string
	value []byte
}

// xattrPrefixes are the name indexes Linux's ext2 and ext4 write; the two
// ACL names are whole names, the rest prefixes.
var xattrPrefixes = []struct {
	index  uint8
	prefix string
}{
	{2, "system.posix_acl_access"}, {3, "system.posix_acl_default"},
	{1, "user."}, {4, "trusted."}, {6, "security."}, {7, "system."},
}

// splitXattr is a whole name's index and rest (false: no namespace ext2 keeps).
func splitXattr(full string) (uint8, string, bool) {
	for _, p := range xattrPrefixes {
		if p.index == 2 || p.index == 3 {
			if full == p.prefix {
				return p.index, "", true
			}
		} else if rest, ok := strings.CutPrefix(full, p.prefix); ok && rest != "" {
			return p.index, rest, true
		}
	}
	return 0, "", false
}

// fullName is the whole name of x ("" for an index this package does not know).
func (x xattr) fullName() string {
	for _, p := range xattrPrefixes {
		if p.index == x.index {
			return p.prefix + x.name
		}
	}
	return ""
}

func pad4(n int) int { return (n + 3) &^ 3 }

// xattrHash is an entry's hash: its name, then its value in 32-bit words
// (e2fsprogs' ext2fs_ext_attr_hash_entry, with the name's bytes signed as
// x86's char).
func xattrHash(x xattr) uint32 {
	var h uint32
	for i := 0; i < len(x.name); i++ {
		h = h<<5 ^ h>>27 ^ uint32(int32(int8(x.name[i])))
	}
	v := make([]byte, pad4(len(x.value)))
	copy(v, x.value)
	for i := 0; i < len(v); i += 4 {
		h = h<<16 ^ h>>16 ^ le.Uint32(v[i:])
	}
	return h
}

// blockHash is an attribute block's hash of its entries' hashes.
func blockHash(xs []xattr) uint32 {
	var h uint32
	for _, x := range xs {
		h = h<<16 ^ h>>16 ^ xattrHash(x)
	}
	return h
}

// decodeXattrs reads the entries of b from offset first; values are at
// offsets into b. A zero word ends the list.
func decodeXattrs(b []byte, first int) ([]xattr, error) {
	var out []xattr
	for off := first; ; {
		if off+4 > len(b) {
			return nil, errBadXattr
		}
		if le.Uint32(b[off:]) == 0 {
			return out, nil
		}
		if off+xattrEntryHead > len(b) {
			return nil, errBadXattr
		}
		nameLen := int(b[off])
		vOff, vSize := int(le.Uint16(b[off+xeValueOffs:])), int64(le.Uint32(b[off+xeValueSize:]))
		end := off + xattrEntryHead + nameLen
		if nameLen == 0 || end > len(b) || le.Uint32(b[off+xeValueInum:]) != 0 ||
			vSize > int64(len(b)) || int64(vOff)+vSize > int64(len(b)) {
			return nil, errBadXattr
		}
		x := xattr{index: b[off+1], name: string(b[off+xattrEntryHead : end])}
		x.value = bytes.Clone(b[vOff : vOff+int(vSize)])
		out = append(out, x)
		off = off + pad4(xattrEntryHead+nameLen)
	}
}

// xattrSpace is the bytes xs takes: entries, the ending word, and values.
func xattrSpace(xs []xattr) int {
	n := 4
	for _, x := range xs {
		n += pad4(xattrEntryHead+len(x.name)) + pad4(len(x.value))
	}
	return n
}

// sortXattrs puts xs in Linux's order: index, name length, name.
func sortXattrs(xs []xattr) {
	sort.Slice(xs, func(i, j int) bool {
		a, b := xs[i], xs[j]
		if a.index != b.index {
			return a.index < b.index
		}
		if len(a.name) != len(b.name) {
			return len(a.name) < len(b.name)
		}
		return a.name < b.name
	})
}

// encodeXattrs writes xs (sorted) into b from offset first, values from
// b's end down; false if they do not fit. b is zeroed first.
func encodeXattrs(b []byte, first int, xs []xattr) bool {
	if first+xattrSpace(xs) > len(b) {
		return false
	}
	clear(b[first:])
	off, top := first, len(b)
	for _, x := range xs {
		vOff := 0
		if len(x.value) > 0 {
			top -= pad4(len(x.value))
			vOff = top
			copy(b[vOff:], x.value)
		}
		b[off], b[off+1] = byte(len(x.name)), x.index
		le.PutUint16(b[off+xeValueOffs:], uint16(vOff))
		le.PutUint32(b[off+xeValueSize:], uint32(len(x.value)))
		le.PutUint32(b[off+xeHash:], xattrHash(x))
		copy(b[off+xattrEntryHead:], x.name)
		off += pad4(xattrEntryHead + len(x.name))
	}
	return true
}

// encodeBlock is an attribute block holding xs with refcount 1.
func encodeBlock(size int, xs []xattr) ([]byte, bool) {
	b := make([]byte, size)
	if !encodeXattrs(b, xattrHeaderSize, xs) {
		return nil, false
	}
	le.PutUint32(b, xattrMagic)
	le.PutUint32(b[xhRefcount:], 1)
	le.PutUint32(b[xhBlocks:], 1)
	le.PutUint32(b[xhHash:], blockHash(xs))
	return b, true
}

// decodeBlock is an attribute block's entries and reference count.
func decodeBlock(b []byte) ([]xattr, uint32, error) {
	if len(b) < xattrHeaderSize || le.Uint32(b) != xattrMagic || le.Uint32(b[xhBlocks:]) != 1 {
		return nil, 0, errBadXattr
	}
	xs, err := decodeXattrs(b, xattrHeaderSize)
	return xs, le.Uint32(b[xhRefcount:]), err
}
