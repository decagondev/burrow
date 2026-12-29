package exfat

// powercut_test.go - the power cut after every single sector a sequence of
// changes writes. The disk takes whole sectors in the order given, so what
// is checked is the order kernel/fs/exfat writes in: at each cut the volume
// mounts, no entry set is damaged or names a free cluster or another
// file's, every file holds what it held before or after the change the cut
// fell in, no file that both have is missing, and only space is lost.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"burrow/kernel/fsattr"
)

func TestPowerCut(t *testing.T) {
	for _, cluster := range []int64{512, 4096} {
		t.Run(fmt.Sprint(cluster), func(t *testing.T) { cutEverywhere(t, cluster) })
	}
}

type cutStep struct {
	name string
	do   func() error
}

// onGrows opens "grows" in place for do.
func onGrows(f *FS, do func(fsattr.BlockFile) error) func() error {
	return func() error {
		b, err := f.OpenBlocks("grows")
		if err != nil {
			return err
		}
		return errors.Join(do(b), b.(io.Closer).Close())
	}
}

func cutSteps(f *FS) []cutStep {
	fill := func(c string, n int) []byte { return bytes.Repeat([]byte(c), n) }
	inPlace := func(c string, n int, off int64) func() error {
		return onGrows(f, func(b fsattr.BlockFile) error { _, err := b.WriteAt(fill(c, n), off); return err })
	}
	truncate := func(n int64) func() error {
		return onGrows(f, func(b fsattr.BlockFile) error { return b.Truncate(n) })
	}
	steps := []cutStep{
		{"create", func() error { return f.WriteFile("new", fill("1", 9000), 0, when) }},
		{"create a long name", func() error { return f.WriteFile(strings.Repeat("n", 200), fill("2", 100), 0, when) }},
		{"replace", func() error { return f.WriteFile("new", fill("3", 5000), 0, when) }},
		{"grow out of the run (PIT-228)", inPlace("h", 9000, 2500)},
		{"grow the chain", inPlace("i", 9000, 11500)},
		{"grow with nothing written", truncate(30000)},
		{"write past the valid length", inPlace("j", 100, 25000)},
		{"shrink", truncate(3000)},
		{"rename in place", func() error { return f.Rename("wall", "mauer") }},
		{"rename to a longer name", func() error { return f.Rename("mauer", "dir/"+strings.Repeat("m", 60)) }},
		{"rename onto a file", func() error { return f.Rename("grows", "new") }},
		{"mkdir", func() error { return f.Mkdir("dir2", 0, when) }},
	}
	for i := 0; i < 40; i++ { // the directory grows
		n := fmt.Sprintf("dir/%d", i)
		steps = append(steps, cutStep{"create " + n, func() error { return f.WriteFile(n, fill("d", 10), 0, when) }})
	}
	return append(steps,
		cutStep{"remove a file", func() error { return f.Remove("new") }},
		cutStep{"remove a directory", func() error { return f.Remove("dir2") }},
		cutStep{"sync", f.Sync})
}

func cutEverywhere(t *testing.T, cluster int64) {
	f, d := volume(t, 1<<20, cluster)
	must(t, f.Mkdir("dir", 0, when))
	must(t, f.WriteFile("kept", bytes.Repeat([]byte("k"), 3000), 0, when))
	must(t, f.WriteFile("grows", bytes.Repeat([]byte("g"), 2500), 0, when))
	must(t, f.WriteFile("wall", bytes.Repeat([]byte("w"), 700), 0, when)) // right behind it
	must(t, f.Sync())
	cuts := 0
	for _, s := range cutSteps(f) {
		img, before := append([]byte(nil), d.b...), treeOf(t, d.b)
		var log []write
		d.log = &log
		must(t, s.do())
		d.log = nil
		after := treeOf(t, d.b)
		renames := strings.HasPrefix(s.name, "rename")
		for i, w := range log {
			copy(img[w.off:], w.data)
			cuts++
			what := fmt.Sprintf("%s, cut after write %d of %d", s.name, i+1, len(log))
			if lost, _, err := verify(img, renames); err != nil || lost < 0 {
				t.Fatalf("%s: %v, %d lost", what, err, lost)
			}
			now := treeOf(t, img)
			checkCut(t, what, before, now, after)
			if !renames {
				repaired(t, what, img, now, cluster)
			}
		}
		mustVerify(t, d, s.name)
	}
	t.Logf("%d cuts", cuts)
}

func checkCut(t *testing.T, what string, before, now, after map[string]string) {
	t.Helper()
	for n, v := range now {
		old, was := before[n]
		new, is := after[n]
		if !(was && v == old) && !(is && v == new) {
			t.Fatalf("%s: %s holds %d bytes it never held", what, n, len(v))
		}
	}
	for n := range before {
		if after[n] != "" && now[n] == "" {
			t.Fatalf("%s: %s is gone", what, n)
		}
	}
	if len(now) < min(len(before), len(after)) { // a rename: neither name
		t.Fatalf("%s: %d names, %d before and %d after", what, len(now), len(before), len(after))
	}
}

// repaired has fsck.exfat, where there is one, repair the cut volume, and
// finds the same files on it, with nothing left to repair. A chain longer
// than its file (the cut fell between the two) it ends at the file's last
// cluster, and calls all of that cluster the file's: at most that much more
// at its end, and nothing lost.
func repaired(t *testing.T, what string, img []byte, want map[string]string, cluster int64) {
	t.Helper()
	tool := fsckTool(t)
	if tool == "" {
		return
	}
	name := filepath.Join(t.TempDir(), "img")
	must(t, os.WriteFile(name, img, 0o600))
	exec.Command(tool, "-y", name).Run() // 1: it repaired something
	if out, err := exec.Command(tool, "-n", name).CombinedOutput(); err != nil {
		t.Fatalf("%s: not repaired: %v\n%s", what, err, out)
	}
	b, err := os.ReadFile(name)
	must(t, err)
	got := treeOf(t, b)
	for n, v := range want {
		if got[n] != v && !(strings.HasPrefix(got[n], v) && int64(len(got[n])-len(v)) < cluster) {
			t.Errorf("%s: %s is not the same once repaired: %d bytes, want %d", what, n, len(got[n]), len(v))
		}
	}
}

func treeOf(t *testing.T, img []byte) map[string]string {
	t.Helper()
	f, err := Mount(bytes.NewReader(append([]byte(nil), img...)))
	must(t, err)
	return tree(t, f)
}
