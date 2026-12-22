package overlay

// cache.go - the overlay's directory cache (BUG-0235), as Linux's dentry
// cache spares its overlay: for each merged directory looked up, the
// layers holding it and the names each of those layers lists. A lookup
// starts at the deepest cached directory instead of walking every layer
// from the top, and a name no layer lists is a miss with no call into the
// tree. Qt looked up thousands of missing icons 7 directories deep in a
// container, 16 tree calls each, and never showed its windows.
// The overlay's own changes keep it true: every change goes through the
// tree, which is wrapped (tree below), and a changed layer path adds its
// name to its directory's names (a name too many costs one real lookup, so
// the names only ever grow) and forgets the changed name and everything
// under it (its layers may differ now). A lookup stores what it found only
// if no change ran meanwhile. Changes made to the layers behind the
// overlay's back are not seen; Linux calls them undefined too.
// Never caches a non-directory or any file's info.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0235).

import (
	"path"
	"strings"
	"sync"

	"burrow/kernel/fsattr"
)

const maxCachedDirs = 4096 // past this the cache starts again

// cdir is a cached merged directory: its layers, top first, and the names
// each lists (names[i] for layers[i]; nil until read).
type cdir struct {
	layers []int
	lower  bool // a lower layer holds the name too (found.lower)
	names  []map[string]bool
}

type dirCache struct {
	mu   sync.Mutex
	gen  uint64 // counts changes begun and ended
	busy int    // changes running
	dirs map[string]*cdir
}

// start is the generation a lookup's stores are checked against.
func (c *dirCache) start() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

// layersOf is dir's cached layers, or nil.
func (c *dirCache) layersOf(dir string) []int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := c.dirs[dir]; d != nil {
		return d.layers
	}
	return nil
}

// place is dir's cached layers (nil: not cached) and whether a lower layer
// holds it too.
func (c *dirCache) place(dir string) ([]int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := c.dirs[dir]; d != nil {
		return d.layers, d.lower
	}
	return nil, false
}

// put caches dir's layers if nothing changed since gen.
func (c *dirCache) put(gen uint64, dir string, layers []int, lower bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen != gen || c.busy > 0 {
		return
	}
	if c.dirs == nil || len(c.dirs) >= maxCachedDirs {
		c.dirs = map[string]*cdir{}
	}
	if d := c.dirs[dir]; d == nil || !sameLayers(d.layers, layers) {
		c.dirs[dir] = &cdir{layers: layers, lower: lower}
	}
}

// holding says which of dir's layers list name: known is false when dir's
// names are not cached for exactly these layers.
func (c *dirCache) holding(dir string, layers []int, name string) (out []int, known bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := c.dirs[dir]
	if d == nil || d.names == nil || !sameLayers(d.layers, layers) {
		return nil, false
	}
	for i, l := range d.layers {
		if d.names[i][name] {
			out = append(out, l)
		}
	}
	return out, true
}

// putNames caches dir's names if nothing changed since gen.
func (c *dirCache) putNames(gen uint64, dir string, layers []int, names []map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen != gen || c.busy > 0 {
		return
	}
	if d := c.dirs[dir]; d != nil && sameLayers(d.layers, layers) {
		d.names = names
	}
}

// begin and end bracket a change to the tree at the overlay names in
// changed, each with the layer it changed in.
func (c *dirCache) begin() {
	c.mu.Lock()
	c.busy++
	c.gen++
	c.mu.Unlock()
}

func (c *dirCache) end(changed []layerName) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.busy--
	c.gen++
	for _, ch := range changed {
		c.changedLocked(ch)
	}
}

// changedLocked adds ch's name to its directory's names in its layer (or
// forgets the directory when that layer is not one of its own) and forgets
// ch and all below it.
func (c *dirCache) changedLocked(ch layerName) {
	if ch.name != "." {
		dir := path.Dir(ch.name)
		if d := c.dirs[dir]; d != nil {
			i := indexOf(d.layers, ch.layer)
			switch {
			case i < 0:
				delete(c.dirs, dir)
			case d.names != nil:
				d.names[i][path.Base(ch.name)] = true
			}
		}
	}
	for k := range c.dirs {
		if ch.name == "." || k == ch.name || strings.HasPrefix(k, ch.name+"/") {
			delete(c.dirs, k)
		}
	}
}

func indexOf(layers []int, l int) int {
	for i, x := range layers {
		if x == l {
			return i
		}
	}
	return -1
}

func sameLayers(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// layerName is a name in the overlay and the layer it is in.
type layerName struct {
	layer int
	name  string
}

// tree is the overlay's view of its tree: every change tells the cache.
type tree struct {
	Tree
	o *FS
}

// names maps the tree's paths to the overlay names they are, in each
// layer whose directory holds them (none for the work directory).
func (t tree) names(paths ...string) []layerName {
	var out []layerName
	for _, p := range paths {
		for l, d := range t.o.dirs {
			if p == d {
				out = append(out, layerName{l, "."})
			} else if rest, ok := strings.CutPrefix(p, d+"/"); ok {
				out = append(out, layerName{l, rest})
			}
		}
	}
	return out
}

func (t tree) change(fn func() error, paths ...string) error {
	t.o.cache.begin()
	defer t.o.cache.end(t.names(paths...))
	return fn()
}

func (t tree) WriteFileAs(name string, data []byte, n fsattr.New) error {
	return t.change(func() error { return t.Tree.WriteFileAs(name, data, n) }, name)
}
func (t tree) MkdirAs(name string, n fsattr.New) error {
	return t.change(func() error { return t.Tree.MkdirAs(name, n) }, name)
}
func (t tree) Symlink(target, name string, n fsattr.New) error {
	return t.change(func() error { return t.Tree.Symlink(target, name, n) }, name)
}
func (t tree) Link(oldname, newname string) error {
	return t.change(func() error { return t.Tree.Link(oldname, newname) }, newname)
}
func (t tree) Remove(name string) error {
	return t.change(func() error { return t.Tree.Remove(name) }, name)
}
func (t tree) Rename(oldname, newname string) error {
	return t.change(func() error { return t.Tree.Rename(oldname, newname) }, oldname, newname)
}
func (t tree) SetXattr(name, attr string, value []byte, how int) error { // opaque
	return t.change(func() error { return t.Tree.SetXattr(name, attr, value, how) }, name)
}
func (t tree) RemoveXattr(name, attr string) error {
	return t.change(func() error { return t.Tree.RemoveXattr(name, attr) }, name)
}
func (t tree) MakeFifoAs(name string, n fsattr.New) error {
	return t.change(func() error { return t.Tree.MakeFifoAs(name, n) }, name)
}
func (t tree) MakeSocketAs(name string, n fsattr.New) error {
	return t.change(func() error { return t.Tree.MakeSocketAs(name, n) }, name)
}
func (t tree) MakeDeviceAs(name string, n fsattr.New, rdev uint64) error { // whiteouts
	return t.change(func() error { return t.Tree.MakeDeviceAs(name, n, rdev) }, name)
}

// Chmod, Chown, Lchown and Chtimes change no name and no layer: the
// embedded Tree's.

// listNames reads the names each of dir's layers lists, for holding.
func (o *FS) listNames(dir string, layers []int) ([]map[string]bool, bool) {
	out := make([]map[string]bool, len(layers))
	for i, l := range layers {
		es, err := o.readDir(o.at(l, dir))
		if err != nil {
			return nil, false
		}
		out[i] = make(map[string]bool, len(es))
		for _, e := range es {
			out[i][e.Name()] = true
		}
	}
	return out, true
}
