package proc

// mountfs.go - what a file system mount(2) makes may ask of its mounter
// (W41-S03): its view of the tree, and its paths resolved as it resolves
// them (an overlay's layers are directories in the mounter's view, named
// relative to its working directory as containers/storage names them).
// Docs: WAVE-41-oci-podman.md (S03).

import "io/fs"

// Files is p's view of the tree (its mount namespace's).
func (p *Process) Files() fs.FS { return p.files() }

// ResolvePath is name resolved from p's root and working directory, its
// links followed, with p's search permission.
func (p *Process) ResolvePath(name string) (string, error) { return p.resolvePath(name, true) }
