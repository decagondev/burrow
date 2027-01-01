package i915

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// testdata/crocus-gltest.txt is what Mesa 26.2.8's crocus asks of a Haswell
// (8086:0412) to draw gltest's picture, written down by Mesa's own stand-in
// for the kernel (src/intel/tools/intel_noop_drm_shim.c with its
// EXECBUFFER2 made to print): E count start length flags, then for each
// buffer O handle bytes flags align at relocations, its relocations R target
// delta at supposed read write, and the words W of those that have any.
type recorded struct {
	flags  uint64
	length uint32
	bufs   []recordedBuffer
}

type recordedBuffer struct {
	bytes, flags uint64
	relocs       []relocation
	words        []uint32
}

func readRecorded(t *testing.T, name string) (r recorded) {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	in := bufio.NewScanner(f)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		kind, rest, _ := strings.Cut(in.Text(), " ")
		var skip uint64
		var x relocation
		b := &recordedBuffer{}
		if n := len(r.bufs); n > 0 {
			b = &r.bufs[n-1]
		}
		switch kind {
		case "E":
			_, err = fmt.Sscanf(rest, "%d %d %d %x", &skip, &skip, &r.length, &r.flags)
		case "O":
			r.bufs = append(r.bufs, recordedBuffer{})
			b = &r.bufs[len(r.bufs)-1]
			_, err = fmt.Sscanf(rest, "%d %d %x", &skip, &b.bytes, &b.flags)
		case "R":
			_, err = fmt.Sscanf(rest, "%d %x %x %x %x %x", &x.Target, &x.Delta, &x.At, &x.Supposed, &x.Read, &x.Write)
			b.relocs = append(b.relocs, x)
		case "W":
			for _, w := range strings.Fields(rest) {
				v, err := strconv.ParseUint(w, 16, 32)
				if err != nil {
					t.Fatal(err)
				}
				b.words = append(b.words, uint32(v))
			}
		}
		if err != nil {
			t.Fatalf("%s: %v", in.Text(), err)
		}
	}
	return r
}

// TestCrocus: what Mesa really asks is understood, every address it left
// open is right, and the commands count as harmless: without that the chip
// would leave out all that loads a register, and the picture be wrong.
func TestCrocus(t *testing.T) {
	r := readRecorded(t, "testdata/crocus-gltest.txt")
	f, g, d, p := card7(t)
	c := d.OpenRender()
	var objects []execObject
	total := 0
	for _, b := range r.bufs {
		h := p.buffer(c, int(b.bytes/pageBytes))
		var raw []byte
		for _, v := range b.words {
			raw = le.AppendUint32(raw, v)
		}
		o := c.Object(h)
		for at := 0; at < len(raw); at += pageBytes {
			o.Mem.WriteAt(raw[at:min(at+pageBytes, len(raw))], int64(at))
		}
		o.Unref()
		objects = append(objects, execObject{Handle: h, Flags: b.flags, Relocations: uint32(len(b.relocs)), RelocationsAt: array(p, b.relocs...)})
		total += len(b.relocs)
	}
	if total < 40 {
		t.Fatalf("%d relocations", total)
	}
	q, list := p.named(0, int(r.length), objects...)
	q.Flags = r.flags &^ execFences
	must(p, c, reqExecbuffer, q)
	p.done(c, objects[0].Handle)
	for i, b := range r.bufs {
		o := c.Object(objects[i].Handle)
		for _, x := range b.relocs {
			w := make([]byte, 4)
			o.Mem.ReadAt(w, int64(x.At))
			if want := uint32(p.told(list, int(x.Target))) + x.Delta; le.Uint32(w) != want {
				t.Errorf("buffer %d at %#x: %#x, want %#x", i, x.At, le.Uint32(w), want)
			}
		}
		o.Unref()
	}
	f.mu.Lock()
	if got := f.regs[0xB010]; got != 0x610000 {
		t.Errorf("the L3's parts were not set (%#x): the batch ran without privilege", got)
	}
	f.mu.Unlock()
	if g.resets.Load() != 0 {
		t.Error("the engine was reset")
	}
	c.Close()
}
