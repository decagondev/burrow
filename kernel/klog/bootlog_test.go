package klog

// bootlog_test.go - the boot log (W51-S03): lines kept and written, new
// ones appended at a flush, five boots kept, the nucleus's lines first, a
// full log counted.

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// mapTree is a BootTree over a map, with whole-file writes only.
type mapTree struct{ m fstest.MapFS }

func (t mapTree) Stat(n string) (fs.FileInfo, error) { return fs.Stat(t.m, n) }
func (t mapTree) Remove(n string) error {
	if _, ok := t.m[n]; !ok {
		return fs.ErrNotExist
	}
	delete(t.m, n)
	return nil
}
func (t mapTree) Rename(a, b string) error {
	f, ok := t.m[a]
	if !ok {
		return fs.ErrNotExist
	}
	t.m[b] = f
	delete(t.m, a)
	return nil
}
func (t mapTree) WriteFile(n string, d []byte) error {
	t.m[n] = &fstest.MapFile{Data: append([]byte(nil), d...), Mode: 0o644, ModTime: time.Now()}
	return nil
}

func TestBootLogWritesAndAppends(t *testing.T) {
	tr := mapTree{fstest.MapFS{}}
	b := NewBootLog(1 << 20)
	b.Write([]byte("[go] one\n"))
	b.Prepend([]byte("[nucleus] zero\n"))
	if err := b.Start(tr, "var/log/boot.log", 5); err != nil {
		t.Fatal(err)
	}
	b.Write([]byte("[go] two\n"))
	if got := string(tr.m["var/log/boot.log"].Data); got != "[nucleus] zero\n[go] one\n" {
		t.Fatalf("before the flush: %q", got)
	}
	b.Flush()
	if got := string(tr.m["var/log/boot.log"].Data); got != "[nucleus] zero\n[go] one\n[go] two\n" {
		t.Fatalf("after the flush: %q", got)
	}
}

func TestBootLogKeepsFive(t *testing.T) {
	tr := mapTree{fstest.MapFS{}}
	for boot := 1; boot <= 7; boot++ {
		b := NewBootLog(1 << 20)
		b.Write([]byte("boot " + string(rune('0'+boot)) + "\n"))
		if err := b.Start(tr, "boot.log", 5); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{"boot.log": "boot 7\n", "boot.log.1": "boot 6\n", "boot.log.4": "boot 3\n"}
	for n, w := range want {
		if f := tr.m[n]; f == nil || string(f.Data) != w {
			t.Errorf("%s: %v, want %q", n, f, w)
		}
	}
	if len(tr.m) != 5 {
		t.Errorf("%d files, want 5", len(tr.m))
	}
}

func TestBootLogFull(t *testing.T) {
	tr := mapTree{fstest.MapFS{}}
	b := NewBootLog(10)
	b.Write([]byte("12345678\n"))
	b.Write([]byte("too long\n"))
	b.Start(tr, "boot.log", 5)
	if got := string(tr.m["boot.log"].Data); !strings.HasPrefix(got, "12345678\n") || !strings.Contains(got, "9 bytes not kept") {
		t.Fatalf("%q", got)
	}
}
