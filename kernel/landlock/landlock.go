// Package landlock is Landlock's rulesets and domains (W38-S03), Linux's
// ABI version 6: a ruleset handles some file system rights, TCP rights
// and scopes and holds rules (a directory or file and the rights beneath
// it; a TCP port and its rights); restricting a process stacks the
// ruleset on its domain as one more layer. An access needing a handled
// right is allowed only if every layer that handles it has a rule for the
// object or a directory above it granting it. Objects are resolved,
// physical paths (Burrow's walker makes them canonical: `..` after a link
// is physical), so a rule covers what lies beneath its path, mounts
// included, as Linux's walk up the mount tree does. Pure: it opens
// nothing and knows nothing of processes. Never lets a layer be changed
// once it is part of a domain.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S03).
package landlock

import (
	"errors"
	"strings"
)

// ABI is the version landlock_create_ruleset reports.
const ABI = 6

// File system rights (include/uapi/linux/landlock.h).
const (
	Execute = 1 << iota
	WriteFile
	ReadFile
	ReadDir
	RemoveDir
	RemoveFile
	MakeChar
	MakeDir
	MakeReg
	MakeSock
	MakeFifo
	MakeBlock
	MakeSym
	Refer
	Truncate
	IoctlDev

	AllFS = 1<<16 - 1
	// FileRights are the rights a rule on a file (not a directory) may hold.
	FileRights = Execute | WriteFile | ReadFile | Truncate | IoctlDev
)

// TCP rights and scopes.
const (
	BindTCP    = 1 << 0
	ConnectTCP = 1 << 1
	AllNet     = BindTCP | ConnectTCP

	ScopeAbstractUnix = 1 << 0
	ScopeSignal       = 1 << 1
	AllScopes         = ScopeAbstractUnix | ScopeSignal

	MaxLayers = 16 // LANDLOCK_MAX_NUM_LAYERS
)

var (
	ErrInvalid  = errors.New("landlock: invalid")         // EINVAL
	ErrNoAccess = errors.New("landlock: no access")       // ENOMSG: nothing handled or allowed
	ErrTooMany  = errors.New("landlock: too many layers") // E2BIG
)

// Ruleset is one landlock_create_ruleset's set, rules added until it is
// used to restrict (then it is copied, so later rules change nothing).
type Ruleset struct {
	FS, Net, Scoped uint64
	Nearest         bool              // unveil: the rights on a path are the nearest named one's alone, not all above it
	paths           map[string]uint64 // a resolved path (io/fs form, "." the root) and its rights
	ports           map[uint16]uint64
}

// NewRuleset checks the handled sets.
func NewRuleset(fs, net, scoped uint64) (*Ruleset, error) {
	switch {
	case fs&^AllFS != 0 || net&^AllNet != 0 || scoped&^AllScopes != 0:
		return nil, ErrInvalid
	case fs == 0 && net == 0 && scoped == 0:
		return nil, ErrNoAccess
	}
	return &Ruleset{FS: fs, Net: net, Scoped: scoped, paths: map[string]uint64{}, ports: map[uint16]uint64{}}, nil
}

// AddPath grants rights beneath path (a directory, or a file with only
// file rights).
func (r *Ruleset) AddPath(path string, rights uint64, isDir bool) error {
	switch {
	case rights == 0:
		return ErrNoAccess
	case rights&^r.FS != 0, !isDir && rights&^FileRights != 0:
		return ErrInvalid
	}
	r.paths[clean(path)] |= rights
	return nil
}

// Show is unveil's rule: path, there or not, has rights and no others; a
// second one for the same path adds to it.
func (r *Ruleset) Show(path string, rights uint64) { r.paths[clean(path)] |= rights & r.FS }

// AddPort grants rights on a TCP port.
func (r *Ruleset) AddPort(port uint64, rights uint64) error {
	switch {
	case rights == 0:
		return ErrNoAccess
	case rights&^r.Net != 0, port > 65535:
		return ErrInvalid
	}
	r.ports[uint16(port)] |= rights
	return nil
}

// Clone is a copy of r that changes apart from it (nil for nil).
func (r *Ruleset) Clone() *Ruleset {
	if r == nil {
		return nil
	}
	c := &Ruleset{FS: r.FS, Net: r.Net, Scoped: r.Scoped, Nearest: r.Nearest, paths: map[string]uint64{}, ports: map[uint16]uint64{}}
	for k, v := range r.paths {
		c.paths[k] = v
	}
	for k, v := range r.ports {
		c.ports[k] = v
	}
	return c
}

// Domain is a process's stack of layers; immutable, shared by its children.
type Domain struct {
	layers []*Ruleset
}

// Restrict is d with r as its newest layer (d may be nil).
func (d *Domain) Restrict(r *Ruleset) (*Domain, error) {
	n := 0
	if d != nil {
		n = len(d.layers)
	}
	if n >= MaxLayers {
		return nil, ErrTooMany
	}
	c := r.Clone()
	nd := &Domain{layers: make([]*Ruleset, 0, n+1)}
	if d != nil {
		nd.layers = append(nd.layers, d.layers...)
	}
	nd.layers = append(nd.layers, c)
	return nd, nil
}

// Layers is how many layers d has.
func (d *Domain) Layers() int {
	if d == nil {
		return 0
	}
	return len(d.layers)
}

// Handles says whether some layer of d handles any of rights.
func (d *Domain) Handles(rights uint64) bool {
	if d == nil {
		return false
	}
	for _, l := range d.layers {
		if l.FS&rights != 0 {
			return true
		}
	}
	return false
}

// Allowed says whether d lets want (one or more file system rights) be
// done to path: every layer handling a wanted right grants it on path or
// a directory above it.
func (d *Domain) Allowed(path string, want uint64) bool {
	if d == nil {
		return true
	}
	path = clean(path)
	for _, l := range d.layers {
		need := want & l.FS
		if need == 0 {
			continue
		}
		if l.beneath(path)&need != need {
			return false
		}
	}
	return true
}

// Granted is the handled rights d grants on path, per layer intersected
// (what a file has there: REFER's comparison of two places).
func (d *Domain) Granted(path string) []uint64 {
	if d == nil {
		return nil
	}
	path = clean(path)
	out := make([]uint64, len(d.layers))
	for i, l := range d.layers {
		out[i] = l.beneath(path) & l.FS
	}
	return out
}

// beneath is the union of l's rights on path and every directory above it
// (Nearest: those of the first of them l names).
func (l *Ruleset) beneath(path string) uint64 {
	var got uint64
	for p := path; ; p = parent(p) {
		on, named := l.paths[p]
		got |= on
		if p == "." || named && l.Nearest {
			return got
		}
	}
}

// PortAllowed says whether d lets want (BindTCP or ConnectTCP) be done on port.
func (d *Domain) PortAllowed(port uint16, want uint64) bool {
	if d == nil {
		return true
	}
	for _, l := range d.layers {
		if l.Net&want != 0 && l.ports[port]&want != want {
			return false
		}
	}
	return true
}

// Scoped says whether d's layers keep scope (ScopeSignal, ScopeAbstractUnix)
// from reaching a process whose domain is target: some layer of d that
// scopes it is not one of target's.
func (d *Domain) Scoped(scope uint64, target *Domain) bool {
	if d == nil {
		return false
	}
	for i, l := range d.layers {
		if l.Scoped&scope == 0 {
			continue
		}
		if target == nil || len(target.layers) <= i || target.layers[i] != l {
			return true
		}
	}
	return false
}

// clean is path in io/fs form: no leading or trailing slash, "." the root.
func clean(path string) string {
	path = strings.Trim(path, "/")
	if path == "" {
		return "."
	}
	return path
}

func parent(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return "."
}

// MayReparent says whether a link or rename may move from (an io/fs path)
// to another directory as to. REFER is the one right every layer handles,
// asked for or not: each layer must grant it on both directories, and the
// file may not gain a handled right by moving (Linux's
// current_check_refer_path). The same directory needs nothing here.
func (d *Domain) MayReparent(from, to string) bool {
	from, to = clean(from), clean(to)
	if d == nil || parent(from) == parent(to) {
		return true
	}
	for _, l := range d.layers {
		if l.beneath(parent(from))&Refer == 0 || l.beneath(parent(to))&Refer == 0 {
			return false
		}
		if gain := l.beneath(to) &^ l.beneath(from) & l.FS &^ Refer; gain != 0 {
			return false
		}
	}
	return true
}
