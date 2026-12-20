package vfs

// bug0231_test.go - BUG-0231: below (the directories only mounts make)
// stat'ed each mount's root under the table's read lock. An overlay's
// root reads its layers back through the same VFS, a second read lock;
// with a mount(2) queued for the write lock in between, Go's RWMutex
// makes the second reader wait for the writer, which waits for the first:
// podman's mounts and stats in the Alpine container hung for good
// (W52-S04, make alpine-smoke).

import (
	"io/fs"
	"testing"
	"testing/fstest"
	"time"
)

// reentrant is a file system whose root's Stat reads through the VFS that
// mounts it, as an overlay over VFS paths does, once a writer is queued.
type reentrant struct {
	v      *VFS
	inside chan struct{}
	queued chan struct{}
}

func (r *reentrant) Open(name string) (fs.File, error) {
	if name == "." {
		r.inside <- struct{}{}
		<-r.queued
		if _, err := r.v.Lstat("etc"); err != nil {
			return nil, err
		}
	}
	return fstest.MapFS{"x": {Data: []byte("x")}}.Open(name)
}

func TestBUG0231BelowDoesNotHoldTheLockIntoAFileSystem(t *testing.T) {
	v := tree(t)
	r := &reentrant{v: v, inside: make(chan struct{}), queued: make(chan struct{})}
	v.Mkdir("mnt")
	if err := v.Mount("mnt/layer", r, "overlay"); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		v.below("mnt") // stats mnt/layer's root
		close(done)
	}()
	<-r.inside
	go v.Mount("tmp/other", fstest.MapFS{}, "tmpfs") // a writer, queued behind below's reader if it still holds one
	time.Sleep(50 * time.Millisecond)
	close(r.queued)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("below deadlocked: it held the read lock while a mount's root read through the VFS with a writer queued")
	}
}
