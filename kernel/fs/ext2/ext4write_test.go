package ext2_test

// ext4write_test.go - the writer on ext3's and ext4's volumes (W57-S03,
// with extents since S04): the tests ext2's writer has, run again on each kind,
// where e2fsck -fn, which every one of them ends with, checks each
// checksum and count too; then what only these volumes have. Docs:
// WAVE-57-ext4.md (S03).

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"burrow/kernel/fs/ext2"
)

// blankOpts are added to mke2fs's by blank and image, for the tests below.
var blankOpts []string

var writtenVariants = []struct {
	name string
	opts []string
}{
	{"ext3", []string{"-t", "ext3"}},
	{"no extents", []string{"-t", "ext4", "-O", "metadata_csum,^64bit,^extent"}},
	{"ext4", []string{"-t", "ext4", "-O", "metadata_csum,64bit,orphan_file"}},
	{"ext4 2KiB", []string{"-t", "ext4", "-b", "2048", "-J", "size=2", "-O", "metadata_csum,64bit"}},
	{"ext4 4KiB, no journal", []string{"-t", "ext4", "-b", "4096", "-O", "^has_journal,metadata_csum,64bit"}},
	{"small inodes", []string{"-t", "ext4", "-I", "128", "-O", "metadata_csum,^64bit"}},
	{"crc16", []string{"-t", "ext4", "-O", "^metadata_csum,uninit_bg,^64bit,^extent"}},
	{"meta_bg", []string{"-t", "ext4", "-g", "256", "-N", "4096", "-O", "metadata_csum,64bit,meta_bg,^resize_inode"}},
	{"a seed of its own", []string{"-t", "ext4", "-O", "metadata_csum,metadata_csum_seed"}},
}

func TestExt4Written(t *testing.T) {
	defer func() { blankOpts = nil }()
	for _, v := range writtenVariants {
		for _, tc := range []struct {
			name string
			f    func(*testing.T)
		}{
			{"random operations", TestRandomOperationsMatchMemfs},
			{"read back", TestWrittenFilesReadBackWithDebugfs},
			{"directories", TestDirectoryGrowsAndShrinks},
			{"full", TestFullVolume},
			{"links", TestHardLinksShareNewContents},
			{"block files", TestBlockFileMatchesAByteSlice},
			{"block files, full", TestBlockFileFullVolumeAndRemoved},
			{"attributes", TestXattrsRandomAgainstMemfs},
			{"devices", TestDeviceNodes},
			{"power cut", TestPowerCutLeavesARepairableVolume},
		} {
			blankOpts = v.opts
			t.Run(v.name+"/"+tc.name, tc.f)
		}
	}
}

// TestGroupsNeverUsed fills a volume whose groups mke2fs left without
// bitmaps, until files lie in each.
func TestGroupsNeverUsed(t *testing.T) {
	for _, opts := range [][]string{
		{"-O", "metadata_csum,64bit"},
		{"-O", "^metadata_csum,uninit_bg,^64bit,^extent"},
		{"-O", "metadata_csum,64bit,meta_bg,^resize_inode"},
		{"-O", "metadata_csum,64bit,^flex_bg"},
	} {
		t.Run(opts[1], func(t *testing.T) {
			img := filepath.Join(t.TempDir(), "w.img")
			run(t, tool(t, "mke2fs"), append(append([]string{"-q", "-F", "-t", "ext4", "-b", "1024", "-g", "2048", "-N", "4096",
				"-J", "size=1", "-E", "lazy_itable_init=1,root_owner=0:0"}, opts...), img, "32M")...)
			uninit := regexp.MustCompile(`BLOCK_UNINIT`)
			before := len(uninit.FindAllString(run(t, tool(t, "dumpe2fs"), img), -1))
			if before == 0 {
				t.Fatal("mke2fs set every group up")
			}
			e, done := mountRW(t, img)
			for d := range 40 {
				if err := e.Mkdir(fmt.Sprint("d", d), 0o755, when); err != nil {
					t.Fatal(err)
				}
				for i := range 30 {
					if err := e.WriteFile(fmt.Sprintf("d%d/%d", d, i), make([]byte, 20000), 0o644, when); err != nil {
						t.Fatal(err)
					}
				}
			}
			done()
			fsck(t, img, "after using the groups")
			if after := len(uninit.FindAllString(run(t, tool(t, "dumpe2fs"), img), -1)); after >= before {
				t.Errorf("%d groups never used, before %d", after, before)
			}
		})
	}
}

// TestManyDirectories: past 65,000 directories in one its count is 1.
func TestManyDirectories(t *testing.T) {
	img := blank(t, "-t", "ext4", "-O", "metadata_csum,^64bit,^extent")
	debugfs(t, img, "mkdir many\nsif many links_count 64999\nq\n")
	e, done := mountRW(t, img)
	defer done()
	for i, want := range []uint32{65000, 1, 1} {
		if err := e.Mkdir(fmt.Sprintf("many/%d", i), 0o755, when); err != nil {
			t.Fatal(err)
		}
		if _, a := attr(t, e, "many"); a.Nlink != want {
			t.Errorf("after %d: %d links, want %d", i+1, a.Nlink, want)
		}
	}
	if err := e.Remove("many/0"); err != nil {
		t.Fatal(err)
	}
	if _, a := attr(t, e, "many"); a.Nlink != 1 {
		t.Errorf("after a removal: %d links", a.Nlink)
	}
}

// TestWrongBitmapIsNotUsed: a block whose bitmap cannot be trusted is not
// given out.
func TestWrongBitmapIsNotUsed(t *testing.T) {
	img := blank(t, "-t", "ext4", "-O", "metadata_csum,^64bit,^extent")
	out := run(t, tool(t, "dumpe2fs"), img)
	b, _ := os.ReadFile(img)
	for _, m := range regexp.MustCompile(`Block bitmap at (\d+)`).FindAllStringSubmatch(out, -1) {
		var blk int
		fmt.Sscan(m[1], &blk)
		b[blk*1024+200] ^= 1
	}
	os.WriteFile(img, b, 0o644)
	f, err := os.OpenFile(img, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	e, err := ext2.MountRW(fileDisk{f})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.WriteFile("new", []byte("x"), 0o644, when); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Errorf("writing: %v", err)
	}
	if _, err := fs.ReadFile(e, "indexed/"+name(3)); err != nil {
		t.Errorf("reading: %v", err)
	}
}
