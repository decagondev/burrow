package keymap

// accents.go - the letters with accents: for dead keys and Compose (an
// accent, then a letter), and for the console's font, which draws a letter
// it has no picture of as its base and its accent (Decompose).

import "strings"

// Accent is one of Linux's dead keys (KT_DEAD's values, K_DGRAVE = 0).
type Accent uint8

const (
	Grave Accent = iota
	Acute
	Circumflex
	Tilde
	Diaeresis
	Cedilla
	Macron
	Breve
	AboveDot
	AboveRing
	DoubleAcute
	Caron
	Ogonek
	accents
)

// letters are each accent's pairs: the letter, then the letter with it.
var letters = [accents]string{
	Grave:       "AÀEÈIÌOÒUÙaàeèiìoòuùNǸnǹWẀwẁYỲyỳЕЀеѐИЍиѝ",
	Acute:       "AÁEÉIÍOÓUÚYÝaáeéiíoóuúyýCĆcćLĹlĺNŃnńRŔrŕSŚsśZŹzźGǴgǵWẂwẃΑΆΕΈΗΉΙΊΟΌΥΎΩΏαάεέηήιίοόυύωώГЃгѓКЌкќ",
	Circumflex:  "AÂEÊIÎOÔUÛaâeêiîoôuûCĈcĉGĜgĝHĤhĥJĴjĵSŜsŝWŴwŵYŶyŷ",
	Tilde:       "AÃNÑOÕaãnñoõIĨiĩUŨuũYỸyỹ",
	Diaeresis:   "AÄEËIÏOÖUÜaäeëiïoöuüyÿYŸWẄwẅΙΪΥΫιϊυϋЕЁеёІЇії",
	Cedilla:     "CÇcçGĢgģKĶkķLĻlļNŅnņRŖrŗSŞsşTŢtţ",
	Macron:      "AĀaāEĒeēIĪiīOŌoōUŪuū",
	Breve:       "AĂaăEĔeĕGĞgğIĬiĭOŎoŏUŬuŭИЙийУЎуў",
	AboveDot:    "CĊcċEĖeėGĠgġIİZŻzż",
	AboveRing:   "AÅaåUŮuů",
	DoubleAcute: "OŐoőUŰuű",
	Caron:       "CČcčDĎdďEĚeěLĽlľNŇnňRŘrřSŠsšTŤtťZŽzžGǦgǧ",
	Ogonek:      "AĄaąEĘeęIĮiįUŲuų",
}

// spacing is what an accent types before a space: ASCII's where it has one.
var spacing = [accents]rune{'`', '\'', '^', '~', '"', '¸', '¯', '˘', '˙', '°', '˝', 'ˇ', '˛'}

// alone is what an accent typed twice gives.
var alone = [accents]rune{'`', '´', '^', '~', '¨', '¸', '¯', '˘', '˙', '°', '˝', 'ˇ', '˛'}

// marks are the characters that stand for an accent after Compose.
const marks = "`'^~\",_u.o" // Grave to AboveRing, in order

type pair struct {
	a    Accent
	base rune
}

var (
	composed   = map[pair]rune{}
	decomposed = map[rune]pair{}
	sequences  = map[[2]rune]rune{}
)

// others are Compose's sequences that are not a letter and an accent: two
// keys, in either order, then what they give.
const others = "ssß aeæ AEÆ oeœ OEŒ /oø /OØ -dđ -DĐ /lł /LŁ thþ THÞ dhð DHÐ =e€ =E€ =c€ =C€ -l£ -L£ =y¥ =Y¥ " +
	"/c¢ |c¢ oc© oC© or® oR® xo¤ <<« >>» !!¡ ??¿ +-± 12½ 14¼ 34¾ ^1¹ ^2² ^3³ muµ so§ xx× :-÷ oo° p!¶ .^· -,¬ ..… --–"

func init() {
	for a, s := range letters {
		r := []rune(s)
		for i := 0; i < len(r); i += 2 {
			p := pair{Accent(a), r[i]}
			composed[p] = r[i+1]
			decomposed[r[i+1]] = p
		}
	}
	for a, mark := range marks {
		for p, r := range composed {
			if p.a == Accent(a) {
				sequences[[2]rune{mark, p.base}] = r
			}
		}
	}
	for _, s := range strings.Fields(others) {
		r := []rune(s)
		sequences[[2]rune{r[0], r[1]}] = r[2]
	}
}

// Decompose is r's letter and accent; false when it has none.
func Decompose(r rune) (base rune, a Accent, ok bool) {
	p, ok := decomposed[r]
	return p.base, p.a, ok
}

// Accented is what accent a and then r type: the letter, the accent alone
// before a space, or, when there is no such letter, both characters.
func Accented(a Accent, r rune) []rune {
	if a >= accents {
		return []rune{r}
	}
	if c, ok := composed[pair{a, r}]; ok {
		return []rune{c}
	}
	if r == ' ' {
		return []rune{spacing[a]}
	}
	return []rune{alone[a], r}
}

// Sequence is what Compose, x, y type; false when there is no such one.
func Sequence(x, y rune) (rune, bool) {
	if r, ok := sequences[[2]rune{x, y}]; ok {
		return r, true
	}
	r, ok := sequences[[2]rune{y, x}]
	return r, ok
}
