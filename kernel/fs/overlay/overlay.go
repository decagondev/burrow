// Package overlay is overlayfs (W41-S03): a merge of lower trees and an
// upper one, the directories of another tree (the mounter's VFS), as Linux's
// overlay merges them for containers. A name is looked up layer by layer
// from the top: the first layer holding it decides its type; a directory
// merges the same directory in the layers below until one is opaque (the
// attribute <prefix>opaque = "y") or holds a non-directory there; a
// whiteout (a character device 0/0 in a higher layer) hides the name
// below. Reads come from the top layer holding a file; the first change to
// a lower file copies it up (copyup.go), and changes go to the upper layer
// only (write.go): a removed lower name leaves a whiteout, a re-created
// directory is opaque, a renamed lower directory is EXDEV (no redirects).
// The lower layers are never written; without an upper layer every change
// is EROFS. Inode numbers carry the layer in their top byte, so two layers'
// files never share one. Pure: it touches the layers only through Tree.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S03), Linux's
// Documentation/filesystems/overlayfs.rst.
package overlay

import (
	"errors"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"syscall"

	"burrow/kernel/fsattr"
)

// Config names the layers, directories of the tree the overlay is made from.
type Config struct {
	Lowers      []string // the lower directories, the highest first
	Upper, Work string   // "" for a read-only overlay; both on one file system
	XattrPrefix string   // "trusted.overlay." (or "user.overlay." with userxattr)
	UID, GID    uint32   // the mounter's fs ids: who owns the work directory New makes (BUG-0226)
}

// FS is a mounted overlay. Safe for concurrent use: changes hold mu.
type FS struct {
	t      Tree // base, wrapped so that every change tells cache (cache.go)
	base   Tree
	cache  dirCache
	dirs   []string // the layers' directories: the upper first when there is one
	upper  bool
	work   string
	prefix string
	mu     sync.Mutex // serialises changes (copy-up, whiteouts, renames)
	tmp    uint64     // names in the work directory
}

// New makes an overlay of c's layers in t; the work directory gets a
// "work" directory of its own, as Linux's: mode 0, the mounter's.
func New(t Tree, c Config) (*FS, error) {
	if len(c.Lowers) == 0 || (c.Upper == "") != (c.Work == "") {
		return nil, syscall.EINVAL
	}
	o := &FS{base: t, prefix: c.XattrPrefix, upper: c.Upper != ""}
	o.t = tree{Tree: t, o: o}
	if o.prefix == "" {
		o.prefix = "trusted.overlay."
	}
	if o.upper {
		o.dirs = append(o.dirs, c.Upper)
		o.work = path.Join(c.Work, "work")
		if _, err := t.Lstat(o.work); errors.Is(err, fs.ErrNotExist) {
			if err := t.MkdirAs(o.work, fsattr.New{UID: c.UID, GID: c.GID}); err != nil {
				return nil, err
			}
		}
	}
	o.dirs = append(o.dirs, c.Lowers...)
	for _, d := range o.dirs {
		if info, err := t.Lstat(d); err != nil || !info.IsDir() {
			return nil, syscall.ENOTDIR
		}
	}
	return o, nil
}

func (o *FS) at(layer int, name string) string { return path.Join(o.dirs[layer], name) }

func isWhiteout(info fs.FileInfo) bool {
	if info.Mode()&fs.ModeCharDevice == 0 {
		return false
	}
	a, _ := fsattr.Of(info)
	return a.Rdev == 0
}

func (o *FS) opaque(layer int, name string) bool {
	v, err := o.t.Xattr(o.at(layer, name), o.prefix+"opaque")
	return err == nil && string(v) == "y"
}

// found is a name's place: the layers holding it (one for a
// non-directory, the merged ones for a directory, the top first), its
// top layer's info, and whether a lower layer holds it too.
type found struct {
	layers []int
	info   fs.FileInfo
	lower  bool
}

func (f found) top() int { return f.layers[0] }

// lookup finds name, never following a final link. It starts from the
// deepest directory on name's path that the cache holds, and skips the
// layers whose cached names lack a component (BUG-0235, cache.go).
func (o *FS) lookup(name string) (found, error) {
	if !fsattr.ValidPath(name) {
		return found{}, fs.ErrInvalid
	}
	all := make([]int, len(o.dirs))
	for i := range all {
		all[i] = i
	}
	if name == "." {
		info, err := o.t.Lstat(o.dirs[0])
		if err != nil {
			return found{}, err
		}
		return found{layers: all, info: info, lower: true}, nil
	}
	gen := o.cache.start()
	parts := strings.Split(name, "/")
	dir, layers, i := ".", all, 0
	for j := len(parts) - 1; j > 0; j-- { // the deepest cached directory
		sub := strings.Join(parts[:j], "/")
		if l := o.cache.layersOf(sub); l != nil {
			dir, layers, i = sub, l, j
			break
		}
	}
	o.cache.put(gen, ".", all, true)
	if f, ok := o.known(name); ok {
		return f, nil
	}
	for ; i < len(parts); i++ {
		sub := strings.Join(parts[:i+1], "/")
		f, err := o.step(o.holding(gen, dir, layers, parts[i]), sub)
		if err != nil {
			return found{}, err
		}
		if f.info.IsDir() {
			o.cache.put(gen, sub, f.layers, f.lower)
		}
		if i == len(parts)-1 {
			return f, nil
		}
		if !f.info.IsDir() {
			return found{}, syscall.ENOTDIR
		}
		dir, layers = sub, f.layers
	}
	panic("overlay: lookup ran past its path")
}

// known is name's place when the cache holds it (a directory looked up
// before, BUG-0263): only its top layer is asked, for its info now.
func (o *FS) known(name string) (found, bool) {
	layers, lower := o.cache.place(name)
	if layers == nil {
		return found{}, false
	}
	info, err := o.t.Lstat(o.at(layers[0], name))
	if err != nil || !info.IsDir() {
		return found{}, false
	}
	return found{layers: layers, info: info, lower: lower}, true
}

// holding is those of dir's layers that list name, from the cache (its
// names read once, BUG-0235); all of layers when they cannot be known.
func (o *FS) holding(gen uint64, dir string, layers []int, name string) []int {
	if out, known := o.cache.holding(dir, layers, name); known {
		return out
	}
	if o.cache.layersOf(dir) == nil {
		return layers // not cached (a change ran): no listing to keep
	}
	names, ok := o.listNames(dir, layers)
	if !ok {
		return layers
	}
	o.cache.putNames(gen, dir, layers, names)
	var out []int
	for i, l := range layers {
		if names[i][name] {
			out = append(out, l)
		}
	}
	return out
}

// step looks sub up in the directories of layers.
func (o *FS) step(layers []int, sub string) (found, error) {
	var f found
	for _, l := range layers {
		info, err := o.t.Lstat(o.at(l, sub))
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			continue
		}
		if err != nil {
			return found{}, err
		}
		if isWhiteout(info) {
			break
		}
		if f.info != nil {
			f.lower = f.lower || !o.upper || l > 0
			if !info.IsDir() || !f.info.IsDir() {
				break // below a top non-directory, or a non-directory below a directory
			}
		} else {
			f.info = info
			f.lower = !o.upper || l > 0
		}
		f.layers = append(f.layers, l)
		if info.IsDir() && o.opaque(l, sub) {
			break
		}
	}
	if f.info == nil {
		return found{}, fs.ErrNotExist
	}
	if !f.info.IsDir() {
		f.layers = f.layers[:1]
	}
	return f, nil
}

// inUpper says whether name's top layer is the upper one.
func (o *FS) inUpper(f found) bool { return o.upper && f.top() == 0 }

// layerInfo is info with its inode number marked with its layer.
type layerInfo struct {
	fs.FileInfo
	name  string
	layer int
}

func (i layerInfo) Name() string { return i.name }
func (i layerInfo) Sys() any {
	a, ok := fsattr.Of(i.FileInfo)
	if !ok {
		return i.FileInfo.Sys()
	}
	a.Ino = a.Ino&(1<<56-1) | uint64(i.layer)<<56
	return a
}

// Lstat describes name, a final link itself.
func (o *FS) Lstat(name string) (fs.FileInfo, error) {
	f, err := o.lookup(name)
	if err != nil {
		return nil, &fs.PathError{Op: "lstat", Path: name, Err: err}
	}
	return layerInfo{f.info, path.Base(name), f.top()}, nil
}

// ReadLink is a link's target, from the top layer holding it.
func (o *FS) ReadLink(name string) (string, error) {
	f, err := o.lookup(name)
	if err != nil {
		return "", &fs.PathError{Op: "readlink", Path: name, Err: err}
	}
	return o.t.ReadLink(o.at(f.top(), name))
}

// entries is directory name's merged listing, sorted, without whiteouts.
func (o *FS) entries(f found, name string) ([]fs.DirEntry, error) {
	seen := map[string]bool{}
	var out []fs.DirEntry
	for _, l := range f.layers {
		es, err := o.readDir(o.at(l, name))
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			if seen[e.Name()] {
				continue
			}
			seen[e.Name()] = true
			info, err := e.Info()
			if err != nil || isWhiteout(info) {
				continue
			}
			out = append(out, fs.FileInfoToDirEntry(layerInfo{info, e.Name(), l}))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

func (o *FS) readDir(dir string) ([]fs.DirEntry, error) {
	d, err := o.t.Open(dir)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	rd, ok := d.(fs.ReadDirFile)
	if !ok {
		return nil, syscall.ENOTDIR
	}
	return rd.ReadDir(-1)
}

// ReadDir is directory name's merged listing (fs.ReadDirFS).
func (o *FS) ReadDir(name string) ([]fs.DirEntry, error) {
	f, err := o.lookup(name)
	if err == nil && !f.info.IsDir() {
		err = syscall.ENOTDIR
	}
	if err != nil {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: err}
	}
	return o.entries(f, name)
}
