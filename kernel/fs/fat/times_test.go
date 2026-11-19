package fat

// times_test.go - Chtimes (W29-S02, utimensat): the write date and time
// (two-second steps) in the entry on the disk, a zero time kept, the root
// accepted.

import (
	"io/fs"
	"testing"
	"time"
)

func TestChtimes(t *testing.T) {
	f, d := writable(t)
	if err := f.WriteFile("notes.txt", []byte("x"), 0o644, mt); err != nil {
		t.Fatal(err)
	}
	m := time.Date(2001, 9, 9, 1, 46, 40, 0, time.UTC)
	if err := f.Chtimes("notes.txt", m, m); err != nil {
		t.Fatal(err)
	}
	if err := f.Chtimes("notes.txt", m, time.Time{}); err != nil {
		t.Fatal(err)
	}
	info, err := fs.Stat(remount(t, d), "notes.txt")
	if err != nil || !info.ModTime().Equal(m) {
		t.Errorf("after a remount: %v, %v; want %v", info.ModTime(), err, m)
	}
	if err := f.Chtimes(".", m, m); err != nil {
		t.Errorf("the root: %v", err)
	}
	if err := f.Chtimes("none", m, m); err == nil {
		t.Error("no such file: no error")
	}
}
