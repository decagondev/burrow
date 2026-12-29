package exfat

// random_test.go - the same seeded operations on exFAT and on memfs, whole
// files and in place, with files kept open across renames and removals; the
// trees compared as the kernel sees them and as a fresh mount does, through
// a page cache or without one, and the volume checked. A failure names its
// seed.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"strings"
	"testing"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/fsattr"
	"burrow/kernel/pagecache"
	"burrow/kernel/vfs"
)

var names = []string{"a", "b", "c", "d/e", "d/f", "a/x", "b/z", "c/a name that needs three of the entries", "c/another long name", "d"}

// open is a file held open, with what it should hold.
type open struct {
	b    fsattr.BlockFile
	want []byte
}

// pair is the two file systems and the files open on the first.
type pair struct {
	t     *testing.T
	r     *rand.Rand
	f     *FS
	m     *memfs.FS
	held  map[string]*open // by the name a file has now
	loose []*open          // files with no name left
}

func TestRandom(t *testing.T) {
	for seed := int64(1); seed <= 24; seed++ {
		f, d := volume(t, 6<<20, []int64{512, 4096, 32 << 10}[seed%3])
		if seed%2 == 0 {
			f.UseCache(pagecache.New(&frames{}, 0))
		}
		p := &pair{t: t, r: rand.New(rand.NewSource(seed)), f: f, m: memfs.New(), held: map[string]*open{}}
		for i := 0; i < 250; i++ {
			what := fmt.Sprintf("seed %d step %d %s", seed, i, p.step())
			if p.r.Intn(40) == 0 {
				f.mu.Lock()
				f.evict(f.root)
				f.mu.Unlock()
			}
			p.checkOpen(what)
			if i%25 == 0 {
				same(t, what, f, p.m)
			}
		}
		for _, o := range p.all() {
			must(t, o.b.(io.Closer).Close())
		}
		must(t, f.Sync())
		what := fmt.Sprintf("seed %d", seed)
		same(t, what, f, p.m)
		ro, err := Mount(bytes.NewReader(d.b))
		must(t, err)
		same(t, what+" mounted again", ro, p.m)
		mustVerify(t, d, what)
	}
}

func (p *pair) all() []*open {
	out := append([]*open(nil), p.loose...)
	for _, o := range p.held {
		out = append(out, o)
	}
	return out
}

func (p *pair) checkOpen(what string) {
	p.t.Helper()
	for _, o := range p.all() {
		size, err := o.b.Size()
		got := make([]byte, len(o.want))
		if err == nil && len(got) > 0 {
			_, err = o.b.ReadAt(got, 0)
		}
		if err != nil || size != int64(len(o.want)) || !bytes.Equal(got, o.want) {
			p.t.Fatalf("%s: an open file differs: %d bytes, want %d, %v", what, size, len(o.want), err)
		}
	}
}

func (p *pair) step() string {
	r := p.r
	n1, n2 := names[r.Intn(len(names))], names[r.Intn(len(names))]
	b := make([]byte, []int{0, 1, 511, 512, 4096, 5000, 40000, 100000}[r.Intn(8)])
	r.Read(b)
	var what string
	var e1, e2 error
	switch r.Intn(12) {
	case 0, 1:
		what = fmt.Sprintf("write %s (%d)", n1, len(b))
		e1, e2 = p.f.WriteFile(n1, b, 0, when), p.m.WriteFile(n1, b, 0, when)
		if o := p.held[n1]; o != nil && e1 == nil {
			o.want = b
		}
	case 2, 3:
		what = "mkdir " + n1
		e1, e2 = p.f.Mkdir(n1, 0o755, when), p.m.Mkdir(n1, 0o755, when)
	case 4:
		what = "remove " + n1
		e1, e2 = p.f.Remove(n1), p.m.Remove(n1)
		if e1 == nil {
			p.unname(n1)
		}
	case 5, 6:
		what = "rename " + n1 + " " + n2
		e1, e2 = p.f.Rename(n1, n2), p.m.Rename(n1, n2)
		if e1 == nil && n1 != n2 {
			p.unname(n2)
			now := map[string]*open{}
			for n, o := range p.held { // the file, or everything in the directory
				if rest, under := strings.CutPrefix(n, n1); under && (rest == "" || rest[0] == '/') {
					n = n2 + rest
				}
				now[n] = o
			}
			p.held = now
		}
	default:
		return p.inPlace(n1, b)
	}
	if (e1 == nil) != (e2 == nil) {
		p.t.Fatalf("%s: exfat %v, memfs %v", what, e1, e2)
	}
	return what
}

func (p *pair) unname(name string) {
	if o := p.held[name]; o != nil {
		p.loose = append(p.loose, o)
		delete(p.held, name)
	}
}

// inPlace writes b into the file at name, or cuts or grows it.
func (p *pair) inPlace(name string, b []byte) string {
	what := "in place " + name
	o := p.held[name]
	if o == nil {
		bf, err := p.f.OpenBlocks(name)
		if err != nil {
			return what + ": " + err.Error()
		}
		o = &open{bf, mustRead(p.t, p.m, name)}
		p.held[name] = o
	}
	resized := func(n int) []byte {
		out := make([]byte, n)
		copy(out, o.want)
		return out
	}
	if p.r.Intn(3) == 0 {
		n := p.r.Intn(150000)
		what += fmt.Sprintf(" truncate %d", n)
		must(p.t, o.b.Truncate(int64(n)))
		o.want = resized(n)
	} else if len(b) > 0 {
		off := p.r.Intn(len(o.want) + 20000)
		what += fmt.Sprintf(" write %d at %d", len(b), off)
		_, err := o.b.WriteAt(b, int64(off))
		must(p.t, err)
		o.want = resized(max(len(o.want), off+len(b)))
		copy(o.want[off:], b)
	}
	must(p.t, p.m.WriteFile(name, o.want, 0, when))
	return what
}

// same compares two trees: names, kinds and contents.
func same(t *testing.T, what string, a, b fs.FS) {
	t.Helper()
	la, lb := tree(t, a), tree(t, b)
	for n, v := range la {
		if w, ok := lb[n]; !ok || v != w {
			t.Fatalf("%s: %s differs (%d bytes here, %d there, there: %v)", what, n, len(v), len(w), ok)
		}
	}
	if len(la) != len(lb) {
		t.Fatalf("%s: %d names here, %d there", what, len(la), len(lb))
	}
}

// tree is every name with its file's data, or "dir".
func tree(t *testing.T, fsys fs.FS) map[string]string {
	t.Helper()
	out := map[string]string{}
	must(t, fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			out[p] = "dir"
			return err
		}
		data, err := fs.ReadFile(fsys, p)
		out[p] = "file " + string(data)
		return err
	}))
	return out
}

// frames is memory for a page cache.
type frames struct{ pages [][]byte }

func (m *frames) PageAlloc() (uint64, error) {
	if len(m.pages) > 500 {
		return 0, errors.New("no memory")
	}
	m.pages = append(m.pages, make([]byte, pagecache.PageBytes))
	return uint64(len(m.pages)) * pagecache.PageBytes, nil
}
func (m *frames) PageFree(uint64)           {}
func (m *frames) Frame(pa uint64) []byte    { return m.pages[pa/pagecache.PageBytes-1] }
func (m *frames) MemInfo() (uint64, uint64) { return 1 << 30, 1 << 29 }

var (
	_ vfs.Writable       = (*FS)(nil)
	_ vfs.Renamer        = (*FS)(nil)
	_ vfs.Syncer         = (*FS)(nil)
	_ fsattr.Timer       = (*FS)(nil)
	_ fsattr.Sizer       = (*FS)(nil)
	_ fsattr.BlockOpener = (*FS)(nil)
)
