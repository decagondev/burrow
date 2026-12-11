package ext2_test

// powercut_test.go - W47-S02: since ext2's metadata waits in a write-back
// block.Cache until Sync, a power cut loses what came after the last Sync,
// as Linux's ext2 does. The volume left on the disk must be one e2fsck -fy
// repairs (exit 0 or 1, never 4: errors left), and it must mount and read
// again: what was synced before the cut is still there.

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"testing"
	"time"

	"burrow/kernel/block"
	"burrow/kernel/fs/ext2"
)

func TestPowerCutLeavesARepairableVolume(t *testing.T) {
	img := blank(t)
	tool(t, "e2fsck")
	f, err := os.OpenFile(img, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	// a small cache with a small cap: some changes reach the disk early,
	// in disk order, and the rest never do
	c := block.NewWriteBackCache(fileDevice{f}, 256<<10, 64<<10)
	e, err := ext2.MountRW(cachedDisk{block.ReaderAt(c), block.WriterAt(c), c})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	kept := []byte("written before the sync\n")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(e.Mkdir("kept", 0o755, now))
	must(e.WriteFile("kept/a", kept, 0o644, now))
	must(e.Sync())
	for i := 0; i < 300; i++ { // after the sync: lost or half written at the cut
		dir := fmt.Sprintf("d%d", i%7)
		if i < 7 {
			must(e.Mkdir(dir, 0o755, now))
		}
		must(e.WriteFile(fmt.Sprintf("%s/f%d", dir, i), bytes.Repeat([]byte{byte(i)}, 1+i*37%5000), 0o644, now))
		if i%3 == 0 && i > 7 {
			must(e.Remove(fmt.Sprintf("d%d/f%d", (i-5)%7, i-5)))
		}
	}
	f.Close() // the cut: what the cache holds is gone

	out, err := exec.Command(tool(t, "e2fsck"), "-fy", img).CombinedOutput()
	if code := exitCode(err); code > 1 {
		t.Fatalf("e2fsck -fy left errors (exit %d):\n%s", code, out)
	}
	fsck(t, img, "after the repair")
	ro, _ := mount(t, img)
	got, err := fs.ReadFile(ro, "kept/a")
	if err != nil || !bytes.Equal(got, kept) {
		t.Errorf("what was synced before the cut: %q, %v", got, err)
	}
}

// exitCode is a command's exit status, 0 when it ran clean.
func exitCode(err error) int {
	if x, ok := err.(*exec.ExitError); ok {
		return x.ExitCode()
	}
	if err != nil {
		return 99
	}
	return 0
}
