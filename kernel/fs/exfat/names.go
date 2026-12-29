package exfat

// names.go - names on an exFAT volume: UTF-16, at most 255 units, compared
// through the volume's own up-case table, and hashed the same way so that a
// reader can skip sets that cannot match. The table is read once at mount.
// Never compares with Unicode's own rules: two systems must agree on which
// names are the same, and the table on the volume is what they agree on.

import (
	"io/fs"
	"strings"
	"syscall"
	"unicode/utf16"
)

// upcase maps every UTF-16 unit to its upper case.
type upcase [1 << 16]uint16

// decodeUpcase expands a table as stored: 0xFFFF and a count stand for that
// many units that are their own upper case.
func decodeUpcase(raw []byte) *upcase {
	var u upcase
	for i := range u {
		u[i] = uint16(i)
	}
	at := 0
	for i := 0; i+1 < len(raw) && at < len(u); i += 2 {
		v := le.Uint16(raw[i:])
		if v == 0xFFFF && i+3 < len(raw) {
			at += int(le.Uint16(raw[i+2:]))
			i += 2
			continue
		}
		u[at] = v
		at++
	}
	return &u
}

// fold is name's key: equal for names the volume holds to be the same.
func (u *upcase) fold(units []uint16) string {
	b := make([]byte, 0, 2*len(units))
	for _, c := range units {
		b = le.AppendUint16(b, u[c])
	}
	return string(b)
}

// hash is the stream entry's NameHash: over the folded name's bytes.
func (u *upcase) hash(units []uint16) uint16 {
	var h uint16
	for _, c := range units {
		v := u[c]
		h = (h<<15 | h>>1) + v&0xFF
		h = (h<<15 | h>>1) + v>>8
	}
	return h
}

func (u *upcase) key(name string) string { return u.fold(utf16.Encode([]rune(name))) }

// newName checks a name a program wants to make.
func newName(name string) ([]uint16, error) {
	units := utf16.Encode([]rune(name))
	switch {
	case len(units) > maxNameLen:
		return nil, syscall.ENAMETOOLONG
	case !listable(name) || strings.ContainsAny(name, "\"*:<>?\\|"):
		return nil, syscall.EINVAL
	}
	for _, c := range units {
		if c < 0x20 {
			return nil, syscall.EINVAL
		}
	}
	return units, nil
}

// listable says whether a name found on the volume can be shown: one
// io/fs takes as a single path element.
func listable(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.Contains(name, "/")
}
