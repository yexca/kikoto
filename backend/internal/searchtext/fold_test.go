package searchtext

import (
	"strings"
	"testing"
)

func TestFoldNormalizesWidthCaseKanaAndWhitespace(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"ＥＸＡＭＰＬＥ　Ｖｏｉｃｅ", "example voice"},
		{"ｻｻﾔｷ", "ささやき"},
		{"ササヤキボイス", "ささやきぼいす"},
		{"ヴォイス・ヽヾ", "ゔぉいす・ゝゞ"},
		{"ボーカル", "ぼーかる"},
		{"ÄÖ Straße", "äö straße"},
		{"  100%\t_off\n ", "100% _off"},
		{"癒し", "愈し"},
	}
	for _, tc := range cases {
		if got := Fold(tc.input); got != tc.want {
			t.Errorf("Fold(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestFoldMatchesHanFormsAcrossScripts(t *testing.T) {
	for _, forms := range [][]string{
		{"鈴木愛奈", "铃木爱奈", "铃木愛奈"},
		{"黒沢", "黑澤", "黑泽"},
		{"桜", "櫻", "樱"},
		{"斎藤", "齋藤", "斋藤"},
		{"竜宮の声", "龍宮の聲", "龙宫の声"},
		{"催眠音声", "催眠音聲"},
		{"頭髮", "头发", "頭髪"},
	} {
		want := Fold(forms[0])
		for _, form := range forms[1:] {
			if got := Fold(form); got != want {
				t.Errorf("Fold(%q) = %q, want %q as for %q", form, got, want, forms[0])
			}
		}
	}
}

// Stored text is folded once more when a new table replaces it, and a needle
// may itself come from folded text, so every form must fold to itself.
func TestHanFormsFoldToThemselves(t *testing.T) {
	seen := map[rune]bool{}
	for line := range strings.Lines(hanVariants) {
		group := []rune(strings.TrimSpace(line))
		if len(group) < 2 {
			t.Fatalf("group %q has no variant", line)
		}
		for _, r := range group {
			if seen[r] {
				t.Errorf("%c is in two groups", r)
			}
			seen[r] = true
			if got := Fold(string(r)); got != string(group[0]) {
				t.Errorf("Fold(%c) = %q, want %c", r, got, group[0])
			}
		}
	}
}
