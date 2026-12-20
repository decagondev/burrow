package overlay

// blocks.go - W41-S10, BUG-0146: a file opened for writing is written in
// place in the upper layer, as ext2's own files are since W33-S03: the
// overlay copies it up and hands back the upper file's fsattr.BlockFile,
// when the tree its upper layer lives in can open one (the VFS over
// ext2). Without it every write to a container's file kept the whole file
// in the kernel's memory until it closed, and a 64 MiB file written twice
// in a 512 MiB machine ran the kernel out of frames. Never opens a lower
// layer's file: only the upper copy. Docs: WAVE-41-oci-podman.md (S10).

import (
	"errors"

	"burrow/kernel/fsattr"
)

// OpenBlocks opens name's upper copy to be written in place
// (errors.ErrUnsupported when the tree cannot, so the caller writes the
// whole file as before).
func (o *FS) OpenBlocks(name string) (fsattr.BlockFile, error) {
	bo, ok := o.base.(fsattr.BlockOpener)
	if !ok {
		return nil, errors.ErrUnsupported
	}
	var bf fsattr.BlockFile
	err := o.change("open", name, func() error {
		if _, err := o.lookup(name); err != nil {
			return err
		}
		if err := o.copyUp(name); err != nil {
			return err
		}
		var err error
		bf, err = bo.OpenBlocks(o.at(0, name))
		return err
	})
	return bf, err
}
