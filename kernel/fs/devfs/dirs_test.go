package devfs

import (
	"errors"
	"io/fs"
	"testing"
)

// TestEmptyDirs: /dev/shm exists, empty, sticky and world-writable, beside
// the devices (W52-S03).
func TestEmptyDirs(t *testing.T) {
	d := New()
	d.Register("null", Null{}, 0o666)
	if err := d.AddDir("shm", fs.ModeSticky|0o777); err != nil {
		t.Fatal(err)
	}
	if err := d.AddDir("shm", 0o755); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a second shm: %v, want ErrExist", err)
	}
	if err := d.AddDir("null", 0o755); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a directory over a device: %v, want ErrExist", err)
	}
	st, err := d.Stat("shm")
	if err != nil || st.Mode() != fs.ModeDir|fs.ModeSticky|0o777 {
		t.Fatalf("stat shm: %v %v", st, err)
	}
	ents, err := fs.ReadDir(d, "shm")
	if err != nil || len(ents) != 0 {
		t.Errorf("shm lists %v %v, want nothing", ents, err)
	}
	f, err := d.Open("shm")
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := f.Stat(); st.Mode() != fs.ModeDir|fs.ModeSticky|0o777 {
		t.Errorf("open shm: mode %v", st.Mode())
	}
	f.Close()
	ents, _ = fs.ReadDir(d, ".")
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
		if e.Name() == "shm" && !e.IsDir() {
			t.Error("shm listed as a file")
		}
	}
	if len(names) != 2 || names[0] != "null" || names[1] != "shm" {
		t.Errorf("/dev lists %v", names)
	}
	if err := d.Register("shm/x", Null{}, 0o666); err != nil {
		t.Errorf("a device below a made directory: %v", err)
	}
}
