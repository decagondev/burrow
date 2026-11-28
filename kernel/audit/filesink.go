// filesink.go - the store's Sink on a file tree (W37-S04): Dir/audit.log
// on the kernel's own tree (the ext2 root), created mode 0600 in a 0750
// directory and kept append-only (APPEND_FL) the whole time it is
// written, so no program, root's included, rewrites it without first
// clearing the flag, which is itself recorded. The kernel writes it
// directly, never through a system call. Rotation keeps Keep old files:
// audit.log.1 is the newest; each is append-only again once moved.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"burrow/kernel/fsattr"
)

// Tree is what FileSink needs of the file tree (*vfs.VFS has it).
type Tree interface {
	Stat(name string) (fs.FileInfo, error)
	MkdirAs(name string, n fsattr.New) error
	WriteFileAs(name string, data []byte, n fsattr.New) error
	OpenBlocks(name string) (fsattr.BlockFile, error)
	Rename(oldname, newname string) error
	Remove(name string) error
	Flags(name string) (uint32, error)
	SetFlags(name string, flags uint32) error
}

const (
	flagAppend  = 0x20 // APPEND_FL
	lastLineMax = 64 << 10
)

// FileSink is Dir/audit.log and its rotated files.
type FileSink struct {
	T    Tree
	Dir  string // an io/fs path: "var/log/audit"
	Keep int    // old files kept
	f    fsattr.BlockFile
}

func (s *FileSink) name(i int) string {
	if i == 0 {
		return s.Dir + "/audit.log"
	}
	return fmt.Sprintf("%s/audit.log.%d", s.Dir, i)
}

// Open makes the directory and the file if they are missing, and marks
// the file append-only. An error means the tree cannot hold the log.
func (s *FileSink) Open() error {
	dir, parts := "", splitPath(s.Dir)
	for i, part := range parts {
		dir += part
		mode := fs.FileMode(0o755) // /var, /var/log
		if i == len(parts)-1 {
			mode = 0o750 // the log's own directory: root's
		}
		if _, err := s.T.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			if err := s.T.MkdirAs(dir, fsattr.New{Mode: fs.ModeDir | mode, Mtime: time.Now()}); err != nil {
				return err
			}
		}
		dir += "/"
	}
	return s.openCurrent()
}

func splitPath(p string) []string {
	var out []string
	for _, part := range bytes.Split([]byte(p), []byte("/")) {
		if len(part) > 0 {
			out = append(out, string(part))
		}
	}
	return out
}

func (s *FileSink) openCurrent() error {
	name := s.name(0)
	if _, err := s.T.Stat(name); errors.Is(err, fs.ErrNotExist) {
		if err := s.T.WriteFileAs(name, nil, fsattr.New{Mode: 0o600, Mtime: time.Now()}); err != nil {
			return err
		}
	}
	if err := s.setAppend(name, true); err != nil {
		return err
	}
	f, err := s.T.OpenBlocks(name)
	if err != nil {
		return err
	}
	s.f = f
	return nil
}

func (s *FileSink) setAppend(name string, on bool) error {
	fl, err := s.T.Flags(name)
	if err != nil {
		return err
	}
	if on {
		fl |= flagAppend
	} else {
		fl &^= flagAppend
	}
	return s.T.SetFlags(name, fl)
}

func (s *FileSink) Size() (int64, error) { return s.f.Size() }

// LastLine is the file's last line (nil when empty).
func (s *FileSink) LastLine() ([]byte, error) {
	size, err := s.f.Size()
	if err != nil || size == 0 {
		return nil, err
	}
	n := min(size, lastLineMax)
	b := make([]byte, n)
	if _, err := s.f.ReadAt(b, size-n); err != nil && err != io.EOF {
		return nil, err
	}
	b = bytes.TrimSuffix(b, []byte("\n"))
	return b[bytes.LastIndexByte(b, '\n')+1:], nil
}

// Append writes p at the end, all of it or an error (a short write's
// bytes stay: they end in no newline, and the next line follows them).
func (s *FileSink) Append(p []byte) error {
	size, err := s.f.Size()
	if err != nil {
		return err
	}
	n, err := s.f.WriteAt(p, size)
	if err == nil && n < len(p) {
		err = io.ErrShortWrite
	}
	return err
}

// Rotate moves audit.log to .1, .1 to .2 and so on, the oldest removed,
// and starts an empty audit.log.
func (s *FileSink) Rotate() error {
	for i := s.Keep; i >= 0; i-- {
		name := s.name(i)
		if _, err := s.T.Stat(name); err != nil {
			continue
		}
		if err := s.setAppend(name, false); err != nil {
			return err
		}
		if i == s.Keep {
			if err := s.T.Remove(name); err != nil {
				return err
			}
			continue
		}
		if err := s.T.Rename(name, s.name(i+1)); err != nil {
			return err
		}
		if err := s.setAppend(s.name(i+1), true); err != nil {
			return err
		}
	}
	return s.openCurrent()
}
