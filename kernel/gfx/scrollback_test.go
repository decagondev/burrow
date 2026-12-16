package gfx

// scrollback_test.go - the console's history (W51-S01): rows kept in
// order up to the limit, the view's pixels as a console that printed the
// same rows, output returning the view to the bottom, and rows of the
// alternate screen and of a scrolling region left out.

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// numbered writes lines "line 1".."line n".
func numbered(c *Console, n int) {
	for i := 1; i <= n; i++ {
		fmt.Fprintf(c, "line %d\r\n", i)
	}
}

// kept is the history as text, oldest first.
func kept(c *Console) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for i := 0; i < c.sb.n; i++ {
		b := make([]rune, c.cols)
		for col, cl := range c.sb.row(i) {
			b[col] = cl.ch
		}
		out = append(out, strings.TrimRight(string(b), " "))
	}
	return out
}

func TestScrollbackKeepsRowsInOrder(t *testing.T) {
	c, _ := term(t, 20, 5)
	numbered(c, 12) // rows show 9..12 and the empty line; 1..8 scrolled off
	got := kept(c)
	if len(got) != 8 || got[0] != "line 1" || got[7] != "line 8" {
		t.Fatalf("kept %q, want line 1..line 8", got)
	}
}

func TestScrollbackLimit(t *testing.T) {
	c, _ := term(t, 20, 5)
	c.SetScrollback(3)
	numbered(c, 12)
	if got := kept(c); strings.Join(got, ",") != "line 6,line 7,line 8" {
		t.Fatalf("kept %q, want the newest three", got)
	}
	c.SetScrollback(0)
	numbered(c, 12)
	if kept, _ := c.Scrollback(); kept != 0 {
		t.Fatalf("scrollback 0 kept %d rows", kept)
	}
}

func TestScrollViewPixels(t *testing.T) {
	c, fb := term(t, 20, 5)
	numbered(c, 12)
	c.ScrollView(6) // the view: lines 3..7
	if _, back := c.Scrollback(); back != 6 {
		t.Fatalf("back = %d, want 6", back)
	}
	ref, refFB := term(t, 20, 5)
	fmt.Fprint(ref, "\x1b[?25lline 3\r\nline 4\r\nline 5\r\nline 6\r\nline 7")
	if !bytes.Equal(fb.Mem, refFB.Mem) {
		t.Fatal("the view's pixels differ from a console showing lines 3..7")
	}
	c.ScrollView(100) // clamped at the oldest row
	if _, back := c.Scrollback(); back != 8 {
		t.Fatalf("back = %d, want 8 (all kept rows)", back)
	}
}

func TestScrollViewReturns(t *testing.T) {
	c, fb := term(t, 20, 5)
	numbered(c, 12)
	live := append([]byte(nil), fb.Mem...)
	c.ScrollView(4)
	c.ScrollView(-4)
	if !bytes.Equal(fb.Mem, live) {
		t.Fatal("moving back and forward again did not restore the live screen")
	}
	c.ScrollView(4)
	fmt.Fprint(c, "x") // output returns the view to the bottom first
	if _, back := c.Scrollback(); back != 0 {
		t.Fatalf("back = %d after output, want 0", back)
	}
	want(t, c, "line 9", "line 10", "line 11", "line 12", "x")
}

func TestScrollbackLeavesOutAltAndRegions(t *testing.T) {
	c, _ := term(t, 20, 5)
	fmt.Fprint(c, "\x1b[?1049h") // a full-screen program's screen
	numbered(c, 12)
	fmt.Fprint(c, "\x1b[?1049l")
	fmt.Fprint(c, "\x1b[2;4r\x1b[4;1H\n\n\n\x1b[r") // scrolls inside rows 2..4
	fmt.Fprint(c, "\x1b[1;1H\x1b[M")                // delete the top line
	if kept, _ := c.Scrollback(); kept != 0 {
		t.Fatalf("kept %d rows from the alternate screen, a region or a deleted line, want 0", kept)
	}
}
