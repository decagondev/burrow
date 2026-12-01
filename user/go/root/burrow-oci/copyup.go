package main

// copyup.go - tmpcopyup (a runtime extension runc and crun share): the
// image's files at a tmpfs mount's target are copied into the new tmpfs,
// so mounting it hides nothing. Burrow has no MS_MOVE, so the files are
// read into memory before the mount and written after; directories,
// regular files and links, with their modes. Never holds more than 32 MiB:
// a bigger tree is copied up to that and the rest is a logged error.
// Docs: WAVE-41-oci-podman.md (S05).

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const copyUpMax = 32 << 20

type saveEntry struct {
	rel, link string
	mode      fs.FileMode
	data      []byte
}

// snapshot reads the tree at dir.
func snapshot(dir string) []saveEntry {
	var out []saveEntry
	total := 0
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		info, err := d.Info()
		if err != nil {
			return nil
		}
		e := saveEntry{rel: rel, mode: info.Mode()}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			e.link, _ = os.Readlink(p)
		case info.Mode().IsRegular():
			if total += int(info.Size()); total > copyUpMax {
				return filepath.SkipAll
			}
			e.data, _ = os.ReadFile(p)
		case !info.IsDir():
			return nil // devices, fifos and sockets stay behind
		}
		out = append(out, e)
		return nil
	})
	return out
}

// restore writes what snapshot read into dir.
func restore(dir string, saved []saveEntry) error {
	for _, e := range saved {
		p := filepath.Join(dir, e.rel)
		var err error
		switch {
		case e.mode.IsDir():
			err = os.Mkdir(p, e.mode.Perm())
		case e.mode&fs.ModeSymlink != 0:
			err = os.Symlink(e.link, p)
		default:
			err = os.WriteFile(p, e.data, e.mode.Perm())
		}
		if err != nil && !os.IsExist(err) {
			return fmt.Errorf("%s: %v", e.rel, err)
		}
	}
	return nil
}
