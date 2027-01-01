package hda

// Real codecs in host tests (W61-S01): testdata/*.txt are the lines the
// hardware report has for a codec, made by scripts/codec2graph.py from
// dumps Linux users published or taken from a PC's hw.txt.

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func number(t *testing.T, s string, base int) uint32 {
	t.Helper()
	v, err := strconv.ParseUint(s, base, 32)
	if err != nil {
		t.Fatal(err)
	}
	return uint32(v)
}

// parseGraph builds the fake codec that report.go's lines describe.
func parseGraph(t *testing.T, text string) map[int]*fakeNode {
	t.Helper()
	nodes := map[int]*fakeNode{}
	afg, low, high := 1, 0x7F, 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		words := strings.Fields(line)
		n := &fakeNode{params: map[uint32]uint32{}}
		if words[0] == "codec" {
			nodes[0] = &fakeNode{params: map[uint32]uint32{}}
			n.params[paramFuncType] = funcAudio
			words = words[1:]
		} else {
			nid := int(number(t, words[0], 16))
			low, high = min(low, nid), max(high, nid)
			nodes[nid] = n
		}
		for _, w := range words[1:] {
			key, val, _ := strings.Cut(w, "=")
			switch key {
			case "id":
				nodes[0].params[paramVendor] = number(t, val, 16)
			case "subsystem":
				n.subsystem = number(t, val, 16)
			case "afg":
				afg = int(number(t, val, 10))
				nodes[afg] = n
			case "from":
				for _, c := range strings.Split(val, ",") {
					n.conns = append(n.conns, int(number(t, c, 16)))
				}
				n.params[paramConnLen] = uint32(len(n.conns))
			case "config":
				n.config = number(t, val, 16)
			case "sense":
				n.sense = number(t, val, 16)
			default:
				id := map[string]uint32{"caps": paramWidgetCaps, "pcm": paramPCM, "pin": paramPinCaps, "ampin": paramInAmpCaps, "ampout": paramOutAmpCaps}[key]
				n.params[id] = number(t, val, 16)
			}
		}
	}
	nodes[0].params[paramNodes] = uint32(afg)<<16 | 1
	nodes[afg].params[paramNodes] = uint32(low)<<16 | uint32(high-low+1)
	return nodes
}

func realCodec(t *testing.T, name string) (*fakeHDA, *Controller, *Codec) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("testdata", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	f := newFakeHDA(parseGraph(t, string(text)))
	c, err := NewController(f, f.page)
	if err != nil {
		t.Fatal(err)
	}
	codec, err := ReadCodec(c, 0)
	if err != nil {
		t.Fatal(err)
	}
	return f, c, codec
}

// TestGraphRebuildsTheCodec: what the report says of a codec is enough to
// make the same codec again, the state of its sockets too.
func TestGraphRebuildsTheCodec(t *testing.T) {
	f, c, codec := realCodec(t, "alc3266-alienware")
	f.nodes[0x21].sense = senseHere
	first := codec.Graph(c)
	if !slices.ContainsFunc(first, func(l string) bool { return strings.HasPrefix(l, "21 ") && strings.Contains(l, " sense=80000000") }) {
		t.Errorf("the plugged headphones are not in the report: %q", first)
	}
	g := newFakeHDA(parseGraph(t, strings.Join(first, "\n")))
	c2, err := NewController(g, g.page)
	if err != nil {
		t.Fatal(err)
	}
	again, err := ReadCodec(c2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if second := again.Graph(c2); !slices.Equal(first, second) {
		t.Errorf("first  %q\nsecond %q", first, second)
	}
}
