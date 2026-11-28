// tail.go - following the stored log (W37-S05): the files oldest first
// (audit.log.4 .. audit.log.1, audit.log), then audit.log as it grows;
// when the kernel rotates it (a new inode at the name), what is left of
// the old one (still open) is read to its end before the new one. Only
// whole lines are taken: the kernel may be part way through one. Never
// writes a file.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const keptFiles = 4 // the kernel keeps audit.log.1 .. audit.log.4

type tailer struct {
	dir  string
	cur  *os.File
	ino  uint64
	part []byte // a line not yet finished
}

func macOf(line []byte) string {
	var m struct{ Mac string }
	json.Unmarshal(line, &m)
	return m.Mac
}

func inode(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ino
	}
	return 0
}

// start opens audit.log and returns every line after the one whose mac is
// cursor (all of them for "", or when it is gone: found is then false),
// and that line.
func (t *tailer) start(cursor string) (lines [][]byte, at []byte, found bool, err error) {
	if err := t.open(); err != nil {
		return nil, nil, false, err
	}
	var all [][]byte
	for i := keptFiles; i >= 1; i-- {
		b, err := os.ReadFile(filepath.Join(t.dir, fmt.Sprintf("audit.log.%d", i)))
		if err != nil {
			continue
		}
		all = append(all, whole(b)...)
	}
	cur, err := t.readCur()
	if err != nil {
		return nil, nil, false, err
	}
	all = append(all, cur...)
	if cursor == "" {
		return all, nil, true, nil
	}
	for i := len(all) - 1; i >= 0; i-- {
		if macOf(all[i]) == cursor {
			return all[i+1:], all[i], true, nil
		}
	}
	return all, nil, false, nil
}

func (t *tailer) open() error {
	f, err := os.Open(filepath.Join(t.dir, "audit.log"))
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	t.cur, t.ino, t.part = f, inode(fi), nil
	return nil
}

// poll returns the lines written since the last call.
func (t *tailer) poll() ([][]byte, error) {
	lines, err := t.readCur()
	if err != nil {
		return lines, err
	}
	fi, err := os.Stat(filepath.Join(t.dir, "audit.log"))
	if err != nil || inode(fi) == t.ino {
		return lines, nil
	}
	more, _ := t.readCur() // rotated: the rest of the old file, then the new one
	lines = append(lines, more...)
	t.cur.Close()
	if err := t.open(); err != nil {
		return lines, err
	}
	more, err = t.readCur()
	return append(lines, more...), err
}

func (t *tailer) readCur() ([][]byte, error) {
	b, err := io.ReadAll(t.cur)
	if err != nil {
		return nil, err
	}
	b = append(t.part, b...)
	i := bytes.LastIndexByte(b, '\n')
	t.part = append([]byte(nil), b[i+1:]...)
	return whole(b[:i+1]), nil
}

// whole splits b into its finished lines, without their newlines.
func whole(b []byte) [][]byte {
	var out [][]byte
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			return out
		}
		if i > 0 {
			out = append(out, append([]byte(nil), b[:i]...))
		}
		b = b[i+1:]
	}
}
