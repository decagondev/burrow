package devfs

// links_test.go - BUG-0086: /dev/stdin and friends as symbolic links.

import (
	"errors"
	"io/fs"
	"testing"
	"time"
)

func TestLinksBug0086(t *testing.T) {
	d, _ := devices(t)
	if err := d.Link("stdin", "/proc/self/fd/0"); err != nil {
		t.Fatal(err)
	}
	if err := d.Link("null", "/x"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("Link over a device = %v, want ErrExist", err)
	}
	var rl fs.ReadLinkFS = d
	if got, err := rl.ReadLink("stdin"); err != nil || got != "/proc/self/fd/0" {
		t.Errorf("ReadLink(stdin) = %q, %v", got, err)
	}
	if _, err := rl.ReadLink("null"); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("ReadLink(null) = %v, want ErrInvalid", err)
	}
	if st, err := rl.Lstat("stdin"); err != nil || st.Mode().Type() != fs.ModeSymlink || st.Size() != 15 {
		t.Errorf("Lstat(stdin) = %v, %v", st, err)
	}
	ents, _ := fs.ReadDir(d, ".")
	found := false
	for _, e := range ents {
		found = found || e.Name() == "stdin" && e.Type() == fs.ModeSymlink
	}
	if !found {
		t.Errorf("ReadDir(.) = %v: no stdin link", ents)
	}
	if _, err := d.Open("stdin"); err == nil {
		t.Error("Open(stdin) succeeded: devfs never opens a link, the walker follows it")
	}
	if err := d.WriteFile("stdin", []byte("x"), 0, time.Time{}); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("WriteFile(stdin) = %v, want ErrPermission", err)
	}
}
