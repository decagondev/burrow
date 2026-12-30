package proc

// shmnames.go - what the names in /dev/shm are to the calls that take a
// path (BUG-0321, W58-S08): stat, access, chmod and chown of an object by
// its name. An object has an owner and a mode as a file does; until W58 it
// had neither, and any user could open another's. The table itself and
// open, unlink and link are shmcalls.go's. Never decides who may change
// what: ownercalls.go has. Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"io/fs"
	"strings"
	"syscall"

	"burrow/kernel/fsattr"
)

func (o *shmObj) info() shmInfo {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.infoLocked()
}

// shmNamed is the object at path in p's IPC namespace, or ENOENT.
func (p *Process) shmNamed(path string) (*shmObj, error) {
	t := &p.jail().ipc.shmNames
	t.mu.Lock()
	defer t.mu.Unlock()
	if o := t.m[strings.TrimPrefix(path, shmPrefix)]; o != nil {
		return o, nil
	}
	return nil, syscall.ENOENT
}

// chmodShm gives a named object mode's permissions.
func (p *Process) chmodShm(path string, mode fs.FileMode) error {
	o, err := p.shmNamed(path)
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.mode = mode.Perm()
	return nil
}

// chownShm gives a named object an owner and a group (fsattr.Keep: not).
func (p *Process) chownShm(path string, uid, gid uint32) error {
	o, err := p.shmNamed(path)
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if uid != fsattr.Keep {
		o.uid = uid
	}
	if gid != fsattr.Keep {
		o.gid = gid
	}
	return nil
}
