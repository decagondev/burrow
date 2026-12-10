package sysblock

import (
	"io/fs"
	"slices"
	"testing"
	"testing/fstest"
)

func sample() []Disk {
	return []Disk{
		{Name: "uba", Major: 180, Minor: 0, Minors: 8, Sectors: 131072, SectorBytes: 512, Removable: true, Model: "QEMU STICK"},
		{Name: "hda", Major: 3, Minor: 0, Minors: 64, Sectors: 4096, SectorBytes: 512,
			Parts: []Part{{Name: "hda1", Number: 1, Start: 2048, Sectors: 1024, Major: 3, Minor: 1}}},
	}
}

func read(t *testing.T, f *FS, name string) string {
	t.Helper()
	b, err := fs.ReadFile(f, name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return string(b)
}

func TestTree(t *testing.T) {
	f := New()
	f.Set(sample())
	if err := fstest.TestFS(f, "block/hda", "dev/block/3:1", "devices/virtual/block/uba/device/model"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"block/hda/size":                        "4096\n",
		"block/hda/dev":                         "3:0\n",
		"block/hda/hda1/start":                  "2048\n",
		"block/hda/hda1/partition":              "1\n",
		"class/block/hda1/size":                 "1024\n",
		"dev/block/180:0/removable":             "1\n",
		"block/uba/device/model":                "QEMU STICK\n",
		"block/uba/queue/logical_block_size":    "512\n",
		"devices/virtual/block/hda/hda1/uevent": "MAJOR=3\nMINOR=1\nDEVNAME=hda1\nDEVTYPE=partition\nPARTN=1\n",
		"devices/virtual/block/hda/uevent":      "MAJOR=3\nMINOR=0\nDEVNAME=hda\nDEVTYPE=disk\n",
	} {
		if got := read(t, f, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if l, _ := f.ReadLink("block/hda"); l != "../devices/virtual/block/hda" {
		t.Errorf("block/hda -> %q", l)
	}
	if l, _ := f.ReadLink("dev/block/3:1"); l != "../../devices/virtual/block/hda/hda1" {
		t.Errorf("dev/block/3:1 -> %q", l)
	}
	ents, _ := fs.ReadDir(f, "class/block")
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"hda", "hda1", "uba"}) {
		t.Errorf("class/block = %v", names)
	}
}

func TestSetReplaces(t *testing.T) {
	f := New()
	f.Set(sample())
	f.Set(sample()[1:]) // the stick pulled out
	if _, err := fs.Stat(f, "block/uba"); err == nil {
		t.Error("a pulled disk is still listed")
	}
	if _, err := fs.Stat(f, "dev/block/180:0"); err == nil {
		t.Error("a pulled disk's number is still listed")
	}
	if !Owns("block") || !Owns("dev/block/3:0") || Owns("devices/platform") || Owns("blocks") {
		t.Error("Owns")
	}
}

func TestPartitions(t *testing.T) {
	f := New()
	f.Set(sample())
	want := "major minor  #blocks  name\n\n" +
		"   3        0       2048 hda\n" +
		"   3        1        512 hda1\n" +
		" 180        0      65536 uba\n"
	if got := string(f.Partitions()); got != want {
		t.Errorf("partitions =\n%s\nwant\n%s", got, want)
	}
}

// W47-S01: stat and /proc/diskstats carry each disk's counters, read when
// the file is opened, in Linux's columns.
func TestStat(t *testing.T) {
	f := New()
	disks := sample()
	n := uint64(0)
	disks[1].Stats = func() []uint64 {
		n++
		return []uint64{n, 0, 8 * n, 2, 1, 0, 8, 3, 0, 5, 5, 0, 0, 0, 0, 1, 1}
	}
	f.Set(disks)
	want := "       1        0        8        2        1        0        8        3        0        5        5        0        0        0        0        1        1\n"
	if got := read(t, f, "block/hda/stat"); got != want {
		t.Errorf("hda stat =\n%q\nwant\n%q", got, want)
	}
	if got := read(t, f, "block/hda/stat"); got[:9] != "       2 " {
		t.Errorf("a second open read %q: not read at open", got)
	}
	if got := read(t, f, "block/uba/stat"); got != "       0        0        0        0        0        0        0        0        0        0        0        0        0        0        0        0        0\n" {
		t.Errorf("uba stat = %q", got)
	}
	wantDS := "   3       0 hda 3 0 24 2 1 0 8 3 0 5 5 0 0 0 0 1 1\n" +
		" 180       0 uba 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0\n"
	if got := string(f.Diskstats()); got != wantDS {
		t.Errorf("diskstats =\n%s\nwant\n%s", got, wantDS)
	}
}
