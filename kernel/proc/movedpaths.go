package proc

// movedpaths.go - open things follow a rename (BUG-0202). Burrow keeps an
// open description's place as a path (file.getPath), and a process's cwd
// as one too, where Linux keeps the dentry: so after a rename of the file,
// or of a directory above it, every *at call through the descriptor, fchdir,
// /proc/<pid>/fd and a relative name from the cwd went to whatever now had
// the old name. .NET's named mutexes keep a descriptor to their shared
// memory directory and must still reach it after it is moved
// (NamedMutex_SharedMemoryDirectoryReplacementDoesNotRedirectFileAccess).
// After a successful rename, every description and cwd at or below the old
// name, in the processes that see the same tree, is moved to the new name.
// BUG-0229: pivot_root and a detaching umount2 move them too (mapPaths):
// bubblewrap reads /proc through a descriptor it opened before both.
// BUG-0252: a description a process in another tree holds too stays: it
// names one place for both, and that one's tree did not move (Firefox's
// content processes detach their old root, sharing its profile's lock).
// Never takes p.mu while holding s.mu (the lock order is s.mu, then p.mu).
// Docs: BUGS_AND_MITIGATIONS.md (BUG-0202), WAVE-48-dotnet.md (S04).

import (
	"io/fs"
	"strings"
)

// movedName is name after from was renamed to to, and whether it moved.
// Names may start with "/" (a cwd) or not (a description's io/fs path).
func movedName(name, from, to string) (string, bool) {
	slash := strings.HasPrefix(name, "/")
	bare := strings.TrimPrefix(name, "/")
	from, to = strings.TrimPrefix(from, "/"), strings.TrimPrefix(to, "/")
	if from == "" || from == "." {
		return name, false
	}
	var out string
	switch {
	case bare == from:
		out = to
	case strings.HasPrefix(bare, from+"/"):
		out = to + bare[len(from):]
	default:
		return name, false
	}
	if slash {
		out = "/" + out
	}
	return out, true
}

// movePaths moves the paths of everything open at or below from, in every
// process whose tree is view, to the same place below to: a rename.
func (s *System) movePaths(view fs.FS, from, to string) {
	s.mapPaths(view, func(name string) (string, bool) { return movedName(name, from, to) }, false)
}

// mapPaths gives every description's path and cwd, in every process whose
// tree is view, the name move says it has now (when it says it moved).
// With treeOnly (a pivot or detach: view's tree moved, not the files), a
// description a process in another tree holds too keeps its name (BUG-0252).
func (s *System) mapPaths(view fs.FS, move func(name string) (string, bool), treeOnly bool) {
	s.mu.Lock()
	procs := make([]*Process, 0, len(s.byPID))
	for _, p := range s.byPID {
		procs = append(procs, p)
	}
	s.mu.Unlock()
	tables, elsewhere := map[*fdTable]bool{}, map[*file]bool{}
	for _, p := range procs {
		if treeOnly && p != s.init && !sameTree(p, view) {
			p.mu.Lock()
			t := p.fds
			p.mu.Unlock()
			t.held(elsewhere)
		}
	}
	for _, p := range procs {
		if p == s.init || !sameTree(p, view) {
			continue
		}
		p.mu.Lock()
		if name, ok := move(p.cwd); ok {
			p.cwd = name
		}
		t := p.fds
		p.mu.Unlock()
		if t != nil && !tables[t] {
			tables[t] = true
			t.mapPaths(move, elsewhere)
		}
	}
}

// held adds the table's descriptions to in.
func (t *fdTable) held(in map[*file]bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, d := range t.fds {
		in[d.file] = true
	}
}

// mapPaths moves the table's descriptions' paths, but none in keep.
func (t *fdTable) mapPaths(move func(name string) (string, bool), keep map[*file]bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, d := range t.fds {
		if d.file == nil || keep[d.file] {
			continue
		}
		if name, ok := move(d.file.getPath()); ok {
			d.file.setPath(name)
		}
	}
}

// sameTree says whether p sees the tree view (a process in another mount
// namespace names files by other paths).
func sameTree(p *Process, view fs.FS) (same bool) {
	defer func() {
		if recover() != nil { // an uncomparable tree: not the same one
			same = false
		}
	}()
	return p.files() == view
}
