package exfat

// owned_test.go - BUG-0289: the volume seen as a user's, written through.

import (
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"burrow/kernel/fsattr"
)

func TestBUG0289OwnedVolume(t *testing.T) {
	f, _ := volume(t, 8<<20, 4096)
	v := f.As(fsattr.Owned{UID: 1000, GID: 1000, FMask: 0o133, DMask: 0o022}).(interface {
		fs.StatFS
		Mkdir(string, fs.FileMode, time.Time) error
		WriteFile(string, []byte, fs.FileMode, time.Time) error
		MountOptions() string
	})
	must(t, v.Mkdir("letters", 0o755, time.Now()))
	must(t, v.WriteFile("letters/brief.txt", []byte("hello"), 0o600, time.Now()))
	if err := fstest.TestFS(v, "letters/brief.txt"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]fs.FileMode{"letters": fs.ModeDir | 0o755, "letters/brief.txt": 0o644} {
		i, err := v.Stat(name)
		must(t, err)
		if a, _ := fsattr.Of(i); a.UID != 1000 || a.GID != 1000 || i.Mode() != want {
			t.Errorf("%s: %+v %v", name, a, i.Mode())
		}
	}
	if string(mustRead(t, f, "letters/brief.txt")) != "hello" {
		t.Error("the volume itself lacks the file")
	}
	if i, _ := f.Stat("letters/brief.txt"); i.Mode() != 0o755 {
		t.Errorf("the plain mount changed: %v", i.Mode())
	}
}
