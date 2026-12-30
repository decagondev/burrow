package proc

// nsbind.go - a namespace bound onto a path (W41-S07): mount(2) with
// MS_BIND from /proc/<pid>[/task/<tid>]/ns/<kind> mounts an "nsfs" of that
// one file over the target, as Linux's nsfs does, so the namespace outlives
// its processes: podman's /run/netns/<name>, which netavark and the runtime
// open and setns into. A bound network namespace holds a reference until
// the mount is taken away. Never binds anything but a namespace file here.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S07).

import (
	"io/fs"
	"sync"
	"syscall"
)

// nsBind is the file system a bound namespace is: its root is the file.
type nsBind struct {
	nf   nsFile
	once sync.Once
}

func (b *nsBind) Open(name string) (fs.File, error) {
	if name != "." {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	nf := b.nf
	return &nf, nil
}

// Stat is the root's: the namespace's number as its inode.
func (b *nsBind) Stat(name string) (fs.FileInfo, error) {
	if name != "." {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
	}
	return nsInfo{b.nf.kind, b.nf.id}, nil
}

// release drops the bound namespace's reference, once.
func (b *nsBind) release() {
	b.once.Do(func() {
		if b.nf.net != nil {
			b.nf.net.leave()
		}
	})
}

type fsOfFS interface{ FSOf(name string) fs.FS }

// nsBindAt is the bound namespace mounted at name, nil for anything else.
func (p *Process) nsBindAt(name string) *nsBind {
	if p.kindOf(name) != "nsfs" {
		return nil
	}
	v, isV := p.files().(fsOfFS)
	if !isV {
		return nil
	}
	b, _ := v.FSOf(name).(*nsBind)
	return b
}

// boundNS is a description of the namespace bound at name, nil for none.
func (p *Process) boundNS(name string) *file {
	b := p.nsBindAt(name)
	if b == nil {
		return nil
	}
	nf := b.nf
	return newFile(nf.hold(), nil)
}

// bindNS mounts the namespace src names at target; done is false when src
// is no namespace file.
func (p *Process) bindNS(m mounter, src, target string, tinfo fs.FileInfo) (done bool, res int64) {
	d, e := p.nsFD(src)
	switch {
	case e != 0:
		return true, e
	case d == nil:
		return false, 0
	}
	defer d.unref()
	nf, isNS := d.f.(*nsFile)
	switch {
	case !isNS:
		return false, 0
	case tinfo.IsDir():
		return true, -int64(syscall.ENOTDIR)
	}
	b := &nsBind{nf: *nf}
	b.nf.held = false // the mount has a hold of its own
	if b.nf.net != nil {
		b.nf.net.enter()
	}
	if err := m.MountOver(target, b, "nsfs", "nsfs", 0); err != nil {
		b.release()
		return true, errno(err)
	}
	return true, 0
}
