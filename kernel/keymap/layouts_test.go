package keymap

// layouts_test.go - the UK, German, French and Spanish layouts
// scripts/keymaps.py makes (testdata/ holds its output): what the keys type,
// read off the printed keyboards; dead keys, Compose, Caps Lock, Ctrl.

import (
	"os"
	"strings"
	"testing"
	"unicode"
)

func load(t *testing.T, name string) *Map {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".bmap")
	if err != nil {
		t.Fatal(err)
	}
	m, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func use(t *testing.T, m *Map) {
	t.Cleanup(func() { Use(us) })
	Use(m)
}

// The keys by their place on a US keyboard, for the tests' scripts.
var places = map[string]int{"S-": 42, "G-": 100, "C-": 29, "caps": 58, "compose": 127, "space": 57, "enter": 28, "esc": 1, "iso": 86}

func init() {
	for key, s := range printable {
		if key != 57 {
			places[s[:1]] = key
		}
	}
}

// typeKeys presses the keys of a script such as "G-e S-2 iso" one by one.
func typeKeys(script string) string {
	var ty Typist
	out := ""
	for _, word := range strings.Fields(script) {
		var held []int
		for len(word) > 2 && word[1] == '-' {
			held = append(held, places[word[:2]])
			out += ty.Key(places[word[:2]], true)
			word = word[2:]
		}
		out += ty.Key(places[word], true)
		ty.Key(places[word], false)
		for _, h := range held {
			ty.Key(h, false)
		}
	}
	return out
}

func TestLayouts(t *testing.T) {
	for _, c := range []struct{ layout, keys, want string }{
		{"gb", "S-3 S-2 S-' G-4 iso S-iso \\ S-\\ S-`", "£\"@€\\|#~¬"},
		{"gb", "y z a S-q", "yzaQ"},
		{"de", "y z [ ; ' - S-3 G-e G-q G-7 G-8 G-9 G-0", "zyüöäß§€@{[]}"},
		{"de", "caps [ ; caps S-[", "ÜÖÜ"},
		{"de", "iso S-iso G-iso G--", "<>|\\"},
		{"de", "= e = space = = S-= a ` o ` space", "é'´àô^"}, // acute, grave, circumflex
		{"de", "= x", "´x"},
		{"fr", "q w a z ; m 2 7 9 0 S-2 S-0", "azqwm,éèçà20"},
		{"fr", "G-e G-0 G-5 G-6 [ e [ u S-[ i ' ! 4", "€@[|êûïù'"},
		{"es", "; S-; ' a ' e S-' u [ a ] G-2 G-3 G-e", "ñÑáéüà+@#€"},
		{"es", "= S-= -", "¡¿'"},
		{"gb", "compose ' e compose e ' compose s s compose = e compose , c compose o a", "ééß€çå"},
		{"gb", "compose q q x", "x"},
		{"gb", "compose esc a", "\x1ba"},
		{"de", "= enter e", "\re"},
		{"de", "C-c C-y C-S-a", "\x03\x1a\x01"}, // Ctrl+Z is where Z is printed
		{"fr", "C-q C-;", "\x01\r"},
		{"us-intl", "' e ` a S-6 o S-' u ' space", "éàôü'"},
	} {
		use(t, load(t, c.layout))
		if got := typeKeys(c.keys); got != c.want {
			t.Errorf("%s: %s types %q, want %q", c.layout, c.keys, got, c.want)
		}
	}
}

// What every layout shares is as the US one has it, but for AltGr.
func TestLayoutsShareTheRest(t *testing.T) {
	for _, name := range []string{"gb", "de", "fr", "es", "us-intl"} {
		m := load(t, name)
		for table := 0; table < Tables; table++ {
			for key, v := range same {
				if key == keyRightAlt {
					v = k(ktShift, kgAltGr)
					if table > AltGr|Shift {
						continue
					}
				}
				if got := m.Entry(table, key); got != v {
					t.Errorf("%s: table %d key %d = %#x, want %#x", name, table, key, got, v)
				}
			}
		}
	}
}

// loadkmap's way, an entry at a time, gives the layout Parse gives.
func TestSetEntryByEntry(t *testing.T) {
	want := load(t, "fr")
	use(t, us)
	for table := 0; table < 4; table++ {
		for key := 1; key < Keys; key++ {
			if !Set(table, key, want.Entry(table, key)) {
				t.Fatal(table, key)
			}
		}
	}
	for table := 0; table < Tables; table++ {
		for key := 0; key < Keys; key++ {
			if Current().Entry(table, key) != want.Entry(table, key) {
				t.Fatalf("table %d key %d", table, key)
			}
		}
	}
	if Set(Tables, 1, 0) || Set(0, Keys, 0) || Set(0, 0, 0) {
		t.Error("a table or key that is not there was set")
	}
	if US().Entry(0, 16) != k(ktLetter, 'q') {
		t.Error("the US layout itself was changed")
	}
}

func TestParseRefuses(t *testing.T) {
	good, _ := os.ReadFile("testdata/de.bmap")
	for _, b := range [][]byte{nil, []byte("bkeymap"), good[:len(good)-1], append([]byte("x"), good...)} {
		if _, err := Parse(b); err == nil {
			t.Errorf("%d bytes accepted", len(b))
		}
	}
}

func TestNameFrom(t *testing.T) {
	for conf, want := range map[string]string{
		"": "", "KEYMAP=de\n": "de", "# KEYMAP=fr\nFONT=x\nKEYMAP=\"us-intl\"": "us-intl",
		"KEYMAP=de\nKEYMAP='es'\n": "es", "KEYMAP=../../etc/shadow": "",
	} {
		if got := NameFrom(conf); got != want {
			t.Errorf("%q names %q, want %q", conf, got, want)
		}
	}
}

// Every pair of accents.go is a letter and the same letter in its own case.
func TestAccents(t *testing.T) {
	for a, s := range letters {
		r := []rune(s)
		if len(r)%2 != 0 {
			t.Fatalf("accent %d has an odd one", a)
		}
		for i := 0; i < len(r); i += 2 {
			if unicode.IsUpper(r[i]) != unicode.IsUpper(r[i+1]) || r[i] == r[i+1] {
				t.Errorf("accent %d: %c %c", a, r[i], r[i+1])
			}
			if b, got, ok := Decompose(r[i+1]); !ok || b != r[i] || got != Accent(a) {
				t.Errorf("Decompose(%c) = %c, %d", r[i+1], b, got)
			}
		}
	}
}
