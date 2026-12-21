package procfs

// vm_test.go - /proc/sys/vm/drop_caches and the page cache in meminfo
// (W33-S01).

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// cached is the fake with a page cache: what it holds and how often it
// was emptied.
type cached struct {
	*fake
	drops int
}

func (c *cached) Memory() Memory {
	return Memory{Total: 512 << 20, Free: 300 << 20, Shared: 1 << 20, Cached: 100 << 20, Mapped: 30 << 20, Kernel: 50 << 20}
}
func (c *cached) DropCaches() { c.drops++ }

func cachedFS() (*FS, *cached) {
	src := &cached{fake: newFake()}
	return New(src, Static{CPUs: 1, Boot: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)}), src
}

func TestDropCachesEmptiesTheCache(t *testing.T) {
	f, src := cachedFS()
	if got := read(t, f, "sys/vm/drop_caches"); got != "0\n" {
		t.Fatalf("drop_caches reads %q", got)
	}
	for _, w := range []string{"", "3\n", "1", "2\n"} {
		if err := f.WriteFile("sys/vm/drop_caches", []byte(w), 0, time.Time{}); err != nil {
			t.Fatalf("write %q: %v", w, err)
		}
	}
	if src.drops != 3 {
		t.Fatalf("%d drops, want 3 (the empty write is the open's truncation)", src.drops)
	}
	if err := f.WriteFile("sys/vm/drop_caches", []byte("4"), 0, time.Time{}); !errors.Is(err, fs.ErrInvalid) {
		t.Fatalf("write 4: %v, want EINVAL", err)
	}
	for _, name := range []string{"uptime", "sys/kernel/hostname", "7/stat"} {
		if err := f.WriteFile(name, []byte("x"), 0, time.Time{}); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("write %s: %v, want EPERM", name, err)
		}
	}
	if err := f.Mkdir("x", 0o755, time.Time{}); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("mkdir: %v", err)
	}
	if err := f.Remove("uptime"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("remove: %v", err)
	}
	if err := fstest.TestFS(f, "sys/vm/drop_caches", "sys/kernel/ostype"); err != nil {
		t.Fatal(err)
	}
}

func TestMeminfoCountsTheCache(t *testing.T) {
	f, _ := cachedFS()
	m := read(t, f, "meminfo")
	for _, want := range []string{"MemAvailable:     409600 kB\n", "Cached:           102400 kB\n", "AnonPages:         62464 kB\n",
		"Mapped:            30720 kB\n", "Slab:              51200 kB\n"} { // 512 - 300 free - 1 shared - 100 cached - 50 kernel = 61 MiB of programs'
		if !strings.Contains(m, want) {
			t.Errorf("meminfo has no %q:\n%s", want, m)
		}
	}
}

// TestW53ReadOnlySysctls: the files W53's programs read (W53-S01):
// GIMP's overcommit_memory, rclone's pipe-max-size, restic's cpuset.
func TestW53ReadOnlySysctls(t *testing.T) {
	f, _ := cachedFS()
	for name, want := range map[string]string{
		"sys/vm/overcommit_memory": "0\n",
		"sys/fs/pipe-max-size":     "1048576\n",
		"self/cpuset":              "/\n",
	} {
		if got := read(t, f, name); got != want {
			t.Errorf("%s reads %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"sys/vm/overcommit_memory", "sys/fs/pipe-max-size"} {
		if err := f.WriteFile(name, []byte("1"), 0, time.Time{}); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("write %s: %v, want EPERM", name, err)
		}
	}
	if err := fstest.TestFS(f, "sys/fs/pipe-max-size", "sys/vm/overcommit_memory"); err != nil {
		t.Fatal(err)
	}
}
