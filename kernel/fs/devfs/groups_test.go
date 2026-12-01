package devfs

// groups_test.go - devices registered under a group's name or directory
// report that group; others stay root's (W40-S10).

import (
	"io/fs"
	"testing"

	"burrow/kernel/fsattr"
)

func TestGroupOfDevices(t *testing.T) {
	f := New()
	f.Group("fb0", 44)
	f.Group("input/", 97)
	f.Register("fb0", Null{}, 0o660)
	f.Register("input/event3", Null{}, 0o660)
	f.Register("null", Null{}, 0o666)
	for name, want := range map[string]uint32{"fb0": 44, "input/event3": 97, "null": 0} {
		file, err := f.Open(name)
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		info, _ := file.Stat()
		a, ok := fsattr.Of(info)
		if want == 0 {
			if ok && (a.GID != 0 || a.UID != 0) {
				t.Errorf("%s has an Attr %+v, want root's", name, a)
			}
			continue
		}
		if !ok || a.GID != want || a.UID != 0 || a.Nlink != 1 {
			t.Errorf("%s: Attr %+v, %v; want gid %d", name, a, ok, want)
		}
		if info.Mode().Perm() != 0o660 {
			t.Errorf("%s mode %v", name, info.Mode())
		}
		st, err := fs.Stat(f, name)
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		if b, _ := fsattr.Of(st); b.GID != want {
			t.Errorf("stat %s: gid %d, want %d", name, b.GID, want)
		}
	}
}
