package fat

// owned_test.go - BUG-0289: the volume seen as a user's, written through.

import (
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"burrow/kernel/fsattr"
)

func TestBUG0289OwnedVolume(t *testing.T) {
	f, d := writable(t)
	v := f.As(fsattr.Owned{UID: 1000, GID: 1000, FMask: 0o133, DMask: 0o022})
	w := v.(interface {
		WriteFile(string, []byte, fs.FileMode, time.Time) error
	})
	if err := w.WriteFile("brief.txt", []byte("hello"), 0o600, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := fstest.TestFS(v, "brief.txt"); err != nil {
		t.Fatal(err)
	}
	i, err := fs.Stat(v, "brief.txt")
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := fsattr.Of(i); a.UID != 1000 || a.GID != 1000 || i.Mode() != 0o644 {
		t.Errorf("%+v %v", a, i.Mode())
	}
	if string(mustRead(t, remount(t, d), "brief.txt")) != "hello" {
		t.Error("the volume itself lacks the file")
	}
}
