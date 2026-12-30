package searchtext

import (
	_ "embed"
	"strings"
	"sync"
	"unicode/utf8"
)

// hanVariants holds one group of equivalent Han characters per line: the form
// every member folds to, then its variants. The pairs are the Unicode CLDR
// Traditional-Simplified transform, which ICU also ships, joined with the
// Japanese forms that differ from the simplified character. A character that
// CLDR leaves out is added to its group by hand; a changed table needs a
// migration that folds the stored search text again.
//
//go:embed han_variants.txt
var hanVariants string

// firstHan is the first character of the lowest CJK ideograph block.
const firstHan = '\u3400'

var hanForms = sync.OnceValue(func() map[rune]rune {
	forms := make(map[rune]rune, utf8.RuneCountInString(hanVariants))
	for line := range strings.Lines(hanVariants) {
		line = strings.TrimSpace(line)
		form, size := utf8.DecodeRuneInString(line)
		for _, variant := range line[size:] {
			forms[variant] = form
		}
	}
	return forms
})

// foldHan returns the form that stands for a Han character's group, or the
// character itself. One form can stand for characters that differ in meaning,
// as 发 does for 發 and 髮, so a search finds more and never less.
func foldHan(r rune) rune {
	if form, ok := hanForms()[r]; ok {
		return form
	}
	return r
}
