//go:build burrow

package main

// overlaymount.go - mount -t overlay (W41-S03): the options read by
// overlay.ParseOptions, each layer's path resolved as the mounter resolves
// it (its root, its working directory, links followed) in its own view of
// the tree, which is the tree the overlay reads and writes its layers in.
// /proc/mounts shows the options as given. Never lets a layer lie inside
// another or the work directory inside the upper one: Linux refuses those
// too (ELOOP, EINVAL). Docs: docs/04-plan/waves/WAVE-41-oci-podman.md.

import (
	"io/fs"
	"strings"
	"syscall"

	"burrow/kernel/fs/overlay"
	"burrow/kernel/proc"
)

// mountedOverlay is an overlay with the options it was mounted with.
type mountedOverlay struct {
	*overlay.FS
	shown string
}

func (m mountedOverlay) MountOptions() string { return m.shown }

func makeOverlay(_, data string, by *proc.Process) (fs.FS, error) {
	t, ok := by.Files().(overlay.Tree)
	if !ok {
		return nil, syscall.ENODEV
	}
	opts, err := overlay.ParseOptions(data)
	if err != nil {
		return nil, err
	}
	c := overlay.Config{XattrPrefix: "trusted.overlay."}
	c.UID, c.GID = by.Cred().FS() // the work directory is the mounter's (BUG-0226)
	if opts.UserXattr {
		c.XattrPrefix = "user.overlay."
	}
	for _, l := range opts.Lowers {
		p, err := by.ResolvePath(l)
		if err != nil {
			return nil, err
		}
		c.Lowers = append(c.Lowers, p)
	}
	if opts.Upper != "" {
		if c.Upper, err = by.ResolvePath(opts.Upper); err != nil {
			return nil, err
		}
		if c.Work, err = by.ResolvePath(opts.Work); err != nil {
			return nil, err
		}
		if within(c.Work, c.Upper) || within(c.Upper, c.Work) {
			return nil, syscall.EINVAL
		}
	}
	layers := append([]string{c.Upper}, c.Lowers...)
	for i, a := range layers {
		for _, b := range layers[i+1:] {
			if a != "" && a != b && (within(a, b) || within(b, a)) {
				return nil, syscall.ELOOP
			}
		}
	}
	o, err := overlay.New(t, c)
	if err != nil {
		return nil, err
	}
	return mountedOverlay{o, opts.Shown}, nil
}

// within says whether a is b or below it.
func within(a, b string) bool { return a == b || b == "." || strings.HasPrefix(a, b+"/") }
