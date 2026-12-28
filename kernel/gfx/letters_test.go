package gfx

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// noLetter are the code points in the ranges below that are not assigned,
// or have no ink to draw.
const noLetter = "΋΍΢"

// Every letter of Latin-1, Latin Extended-A, Greek and Cyrillic has a
// picture, in the rows it may use, and no two of one alphabet look the same.
func TestLetters(t *testing.T) {
	for _, span := range [][2]rune{{0xA0, 0x17F}, {0x384, 0x3CE}, {0x400, 0x45F}} {
		seen := map[[GlyphH]uint8]rune{}
		for r := span[0]; r <= span[1]; r++ {
			if strings.ContainsRune(noLetter, r) || !unicode.IsPrint(r) && r != 0xA0 && r != 0xAD {
				continue
			}
			g := picture(r)
			if g == nil {
				t.Errorf("%c (U+%04X) has no picture", r, r)
				continue
			}
			if other, twice := seen[*g]; twice && unicode.IsLetter(r) && unicode.IsLetter(other) && !strings.ContainsRune("ÐĐ", other) {
				t.Errorf("%c and %c (U+%04X) are drawn the same", other, r, r)
			}
			seen[*g] = r
		}
	}
	for r, src := range letterSource {
		if rows := strings.Fields(src); len(rows) != GlyphH {
			t.Errorf("%c has %d rows", r, len(rows))
		}
	}
	for r, src := range small {
		if rows := strings.Fields(src); len(rows) != 5 && len(rows) != 6 {
			t.Errorf("small %c has %d rows", r, len(rows))
		}
	}
	if from, to := len([]rune(alikeFrom)), len([]rune(alikeTo)); from != to {
		t.Errorf("alike: %d characters, %d pictures", from, to)
	}
}

// A letter on the console is its picture, and one it has none of a box.
func TestConsoleDrawsLetters(t *testing.T) {
	c, _ := term(t, 20, 3)
	c.Write([]byte("é語"))
	g := picture('é')
	for y := 0; y < GlyphH; y++ {
		for x := 0; x < GlyphW; x++ {
			if ink := c.fb.At(x*c.scale, y*c.scale) == c.fg; ink != (g[y]&(1<<(GlyphW-1-x)) != 0) {
				t.Fatalf("é: pixel %d,%d ink %v", x, y, ink)
			}
		}
	}
	if picture('語') != nil {
		t.Error("a character with no picture has one")
	}
}

// TestLettersSheet writes the font as a picture to look at (LETTERS=file.ppm).
func TestLettersSheet(t *testing.T) {
	path := os.Getenv("LETTERS")
	if path == "" {
		t.Skip("LETTERS names no file")
	}
	const scale, cols = 3, 64
	var all []rune
	for r := rune(0x21); r < 0x17F; r++ {
		all = append(all, r)
	}
	for r := rune(0x384); r <= 0x45F; r++ {
		all = append(all, r)
	}
	all = append(all, []rune("‘’‚“”„–—…•‹›€")...)
	w, h := cols*CellW*scale, (len(all)/cols+1)*CellH*scale
	out := []byte("P6\n" + strconv.Itoa(w) + " " + strconv.Itoa(h) + "\n255\n")
	pix := make([]byte, w*h*3)
	for i, r := range all {
		g := picture(r)
		if g == nil {
			g = &boxGlyph
		}
		for y := 0; y < GlyphH*scale; y++ {
			for x := 0; x < GlyphW*scale; x++ {
				if g[y/scale]&(1<<(GlyphW-1-x/scale)) != 0 {
					at := ((i/cols*CellH*scale+y)*w + i%cols*CellW*scale + x) * 3
					pix[at], pix[at+1], pix[at+2] = 255, 255, 255
				}
			}
		}
	}
	if err := os.WriteFile(path, append(out, pix...), 0o644); err != nil {
		t.Fatal(err)
	}
}
