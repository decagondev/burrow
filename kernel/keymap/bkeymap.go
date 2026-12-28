package keymap

// bkeymap.go - reads the binary keymap file that busybox's loadkmap reads
// and dumpkmap writes: "bkeymap", a byte for each of 256 tables saying
// whether it is there, then those tables, 128 little-endian entries each.
// scripts/keymaps.py makes one for each Latin layout of X's.

import (
	"encoding/binary"
	"errors"
	"strings"
)

const (
	magic     = "bkeymap"
	maxTables = 256 // MAX_NR_KEYMAPS
)

// Parse reads a keymap file over the US layout: a table the file does not
// have stays as it is there. Tables past the four modifiers are skipped.
func Parse(b []byte) (*Map, error) {
	if len(b) < len(magic)+maxTables || string(b[:len(magic)]) != magic {
		return nil, errors.New("not a bkeymap file")
	}
	has, data := b[len(magic):len(magic)+maxTables], b[len(magic)+maxTables:]
	m := *us
	for t, there := range has {
		if there != 1 {
			continue
		}
		if len(data) < 2*Keys {
			return nil, errors.New("the keymap file ends too early")
		}
		if t < Tables {
			tab := &Table{}
			for i := range tab {
				tab[i] = binary.LittleEndian.Uint16(data[2*i:])
			}
			m.tables[t] = tab
		}
		data = data[2*Keys:]
	}
	return &m, nil
}

// NameFrom is the layout a vconsole.conf names (KEYMAP=de), "" for none.
// The last line wins, as in a shell; quotes are taken off.
func NameFrom(conf string) string {
	name := ""
	for _, line := range strings.Split(conf, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "KEYMAP="); ok {
			name = strings.Trim(v, `"'`)
		}
	}
	if strings.ContainsAny(name, "/\x00") {
		return ""
	}
	return name
}
