package proc_test

// personality_test.go - W35-S05: personality(2) as gdb uses it around each
// program it starts: read (0xFFFFFFFF), set ADDR_NO_RANDOMIZE, read back,
// put back; a fork child inherits it, a plain execve keeps it, a set-id
// execve clears ADDR_NO_RANDOMIZE (PER_CLEAR_ON_SETID) and keeps the rest.

import (
	"io/fs"
	"testing"
	"testing/fstest"

	"burrow/kernel/vfs"
)

const (
	nrPersonality      = 135
	personaQuery       = 0xFFFFFFFF
	addrNoRandomize    = 0x0040000
	shortInode         = 0x1000000 // a flag PER_CLEAR_ON_SETID leaves alone
	personaLinuxDomain = 0
)

func TestPersonalityAsGdbUsesIt(t *testing.T) {
	r := newRigWith(t, fstest.MapFS{
		"bin/setid": {Data: program(), Mode: 0o755 | fs.ModeSetuid, Sys: vfs.Attr{UID: 1000, GID: 1000}},
	})
	p := r.spawn()
	if got := r.call(p, nrPersonality, personaQuery); got != personaLinuxDomain {
		t.Fatalf("personality(query) = %#x, want PER_LINUX", got)
	}
	if old := r.call(p, nrPersonality, addrNoRandomize); old != 0 {
		t.Errorf("setting ADDR_NO_RANDOMIZE answered %#x, want the old 0", old)
	}
	if got := r.call(p, nrPersonality, personaQuery); got != addrNoRandomize {
		t.Errorf("read back %#x, want ADDR_NO_RANDOMIZE", got)
	}
	_, kid := r.forkChild(p, p.TID())
	if got := r.callAs(kid, nrPersonality, personaQuery); got != addrNoRandomize {
		t.Errorf("a fork child reads %#x, want its parent's ADDR_NO_RANDOMIZE", got)
	}
	r.call(p, nrPersonality, addrNoRandomize|shortInode)
	if e := r.call(p, 59, r.str(p, scratch, "/bin/prog"), 0, 0); e != 0 {
		t.Fatalf("execve = %d", e)
	}
	if got := r.call(p, nrPersonality, personaQuery); got != addrNoRandomize|shortInode {
		t.Errorf("a plain execve changed it to %#x", got)
	}
	r.call(p, nrSetresuid, 2000, 2000, 2000)
	if e := r.call(p, 59, r.str(p, scratch, "/bin/setid"), 0, 0); e != 0 {
		t.Fatalf("set-id execve = %d", e)
	}
	if got := r.call(p, nrPersonality, personaQuery); got != shortInode {
		t.Errorf("after a set-id execve %#x, want ADDR_NO_RANDOMIZE cleared (%#x)", got, shortInode)
	}
}
