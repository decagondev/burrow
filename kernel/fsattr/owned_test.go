package fsattr

// owned_test.go - BUG-0289: mount's uid=, gid= and masks, and the files they show.

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestBUG0289ParseOwned(t *testing.T) {
	for data, want := range map[string]string{
		"":                             "uid=0,gid=0,fmask=0022,dmask=0022",
		"uid=1000,gid=100":             "uid=1000,gid=100,fmask=0022,dmask=0022",
		"rw,uid=1000,umask=077,quiet":  "uid=1000,gid=0,fmask=0077,dmask=0077",
		"umask=0,fmask=133,iocharset=": "uid=0,gid=0,fmask=0133,dmask=0000",
	} {
		if o, err := ParseOwned(data, PlainOwned); err != nil || o.String() != want {
			t.Errorf("%q: %v, %v, not %s", data, o, err, want)
		}
	}
	for _, data := range []string{"uid=", "uid=me", "gid=-1", "umask=9"} {
		if _, err := ParseOwned(data, PlainOwned); err == nil {
			t.Errorf("%q is accepted", data)
		}
	}
}

func TestBUG0289OwnedInfo(t *testing.T) {
	files := fstest.MapFS{"a": {Mode: 0o755}, "locked": {Mode: 0o555}, "d": {Mode: fs.ModeDir | 0o755}}
	o := Owned{UID: 1000, GID: 100, FMask: 0o133, DMask: 0o022}
	for name, want := range map[string]fs.FileMode{"a": 0o644, "locked": 0o444, "d": fs.ModeDir | 0o755} {
		i, err := files.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if i = o.Info(i); i.Mode() != want {
			t.Errorf("%s: mode %v, not %v", name, i.Mode(), want)
		}
		if a, ok := Of(i); !ok || a.UID != 1000 || a.GID != 100 {
			t.Errorf("%s: %+v", name, a)
		}
	}
}
