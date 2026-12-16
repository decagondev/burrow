package klog

// bootlog.go - every line of this boot kept for /var/log/boot.log
// (W51-S03, E32.F05): Write only appends in memory (never touches a file,
// so a file system that logs cannot deadlock it), and Flush, from the
// syncer, writes what is new. Start rotates boot.log to boot.log.1 and on,
// keeping Keep boots. Past MaxBytes lines are counted, not kept.
// Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S03).

import (
	"errors"
	"fmt"
	"io/fs"
	"sync"

	"burrow/kernel/fsattr"
)

// BootTree is what a boot log needs of the file tree (*vfs.VFS has it).
type BootTree interface {
	Stat(name string) (fs.FileInfo, error)
	Rename(oldname, newname string) error
	Remove(name string) error
	WriteFile(name string, data []byte) error
}

// blockTree is a tree that opens files in place (ext2): new lines are
// written at the end; otherwise the whole file is written again.
type blockTree interface {
	OpenBlocks(name string) (fsattr.BlockFile, error)
}

// BootLog keeps the boot's lines and writes them to one file.
type BootLog struct {
	mu       sync.Mutex
	buf      []byte
	max      int
	dropped  int
	flushMu  sync.Mutex // one Flush at a time
	tree     BootTree
	path     string
	blocks   fsattr.BlockFile
	written  int // bytes of buf in the file
	reported int // dropped bytes the file has been told of
}

// NewBootLog keeps up to maxBytes.
func NewBootLog(maxBytes int) *BootLog { return &BootLog{max: maxBytes} }

func (b *BootLog) Write(p []byte) (int, error) {
	b.mu.Lock()
	room := b.max - len(b.buf)
	if room >= len(p) {
		b.buf = append(b.buf, p...)
	} else {
		b.dropped += len(p)
	}
	b.mu.Unlock()
	return len(p), nil
}

// Prepend puts lines written before the log began (the nucleus's) first.
func (b *BootLog) Prepend(p []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tree == nil && len(p)+len(b.buf) <= b.max {
		b.buf = append(append([]byte(nil), p...), b.buf...)
	}
}

// Bytes is a copy of what is kept.
func (b *BootLog) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf...)
}

// RotateBootLogs moves path.(keep-2) .. path.1 and path one up, dropping
// path.(keep-1), so path is free for this boot.
func RotateBootLogs(t BootTree, path string, keep int) error {
	name := func(i int) string {
		if i == 0 {
			return path
		}
		return fmt.Sprintf("%s.%d", path, i)
	}
	if keep < 1 {
		keep = 1
	}
	if err := t.Remove(name(keep - 1)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for i := keep - 2; i >= 0; i-- {
		if _, err := t.Stat(name(i)); err != nil {
			continue
		}
		if err := t.Rename(name(i), name(i+1)); err != nil {
			return err
		}
	}
	return nil
}

// Start rotates path's old boots and writes the lines so far to path.
func (b *BootLog) Start(t BootTree, path string, keep int) error {
	if err := RotateBootLogs(t, path, keep); err != nil {
		return err
	}
	if err := t.WriteFile(path, nil); err != nil {
		return err
	}
	b.flushMu.Lock()
	b.tree, b.path, b.written = t, path, 0
	if bt, ok := t.(blockTree); ok {
		if f, err := bt.OpenBlocks(path); err == nil {
			b.blocks = f
		}
	}
	b.flushMu.Unlock()
	return b.Flush()
}

// Path is the file the log is written to ("" before Start).
func (b *BootLog) Path() string {
	b.flushMu.Lock()
	defer b.flushMu.Unlock()
	return b.path
}

// Flush writes the lines not yet in the file. Never called with mu held,
// and never holds mu while writing, so the tree may log.
func (b *BootLog) Flush() error {
	b.flushMu.Lock()
	defer b.flushMu.Unlock()
	if b.tree == nil {
		return nil
	}
	b.mu.Lock()
	if b.dropped > b.reported {
		note := fmt.Sprintf("[bootlog] %d bytes not kept: the log is full\n", b.dropped-b.reported)
		b.reported = b.dropped
		b.buf = append(b.buf, note...)
	}
	end := len(b.buf)
	if end == b.written {
		b.mu.Unlock()
		return nil
	}
	var data []byte
	if b.blocks != nil {
		data = append([]byte(nil), b.buf[b.written:end]...)
	} else {
		data = append([]byte(nil), b.buf[:end]...)
	}
	b.mu.Unlock()
	var err error
	if b.blocks != nil {
		_, err = b.blocks.WriteAt(data, int64(b.written))
	} else {
		err = b.tree.WriteFile(b.path, data)
	}
	if err == nil {
		b.written = end
	}
	return err
}
