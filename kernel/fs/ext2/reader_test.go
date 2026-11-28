package ext2_test

// reader_test.go - BUG-0129: a file open for reading sees what is written
// to it after its open (tail -f, W37-S05's auditshipd following the audit
// log the kernel appends to), with and without the page cache.

import (
	"bytes"
	"io"
	"testing"

	"burrow/kernel/pagecache"
	"burrow/kernel/pagecache/pagecachetest"
)

func TestBUG0129ReaderSeesLaterWrites(t *testing.T) {
	tool(t, "mke2fs")
	for _, cached := range []bool{false, true} {
		img := blank(t)
		e, done := mountRW(t, img)
		if cached {
			e.UseCache(pagecache.New(pagecachetest.New(), 0))
		}
		if err := e.WriteFile("log", []byte("one\n"), 0o644, when); err != nil {
			t.Fatal(err)
		}
		r, err := e.Open("log")
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := io.ReadAll(r); string(got) != "one\n" {
			t.Fatalf("cache %v: first read %q", cached, got)
		}
		b, err := e.OpenBlocks("log")
		if err != nil {
			t.Fatal(err)
		}
		more := bytes.Repeat([]byte("two, past a block or two\n"), 400)
		if _, err := b.WriteAt(more, 4); err != nil {
			t.Fatal(err)
		}
		if got, _ := io.ReadAll(r); !bytes.Equal(got, more) {
			t.Fatalf("cache %v: after an append the reader read %d bytes, want %d", cached, len(got), len(more))
		}
		if fi, _ := r.Stat(); fi.Size() != int64(4+len(more)) {
			t.Fatalf("cache %v: the reader's Stat says %d bytes", cached, fi.Size())
		}
		if err := e.WriteFile("log", []byte("new"), 0o644, when); err != nil { // rewritten whole
			t.Fatal(err)
		}
		buf := make([]byte, 8)
		if n, _ := r.(io.ReaderAt).ReadAt(buf, 0); string(buf[:n]) != "new" {
			t.Fatalf("cache %v: after a rewrite the reader reads %q", cached, buf[:n])
		}
		r.Close()
		done()
		fsck(t, img, "after the reads")
	}
}
