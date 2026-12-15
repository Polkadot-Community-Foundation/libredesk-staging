package pcfai

import (
	"strings"
	"unicode"
)

// maxWords bounds the comparison; longer texts are cut, which keeps the LCS table small.
const maxWords = 1500

// words lowercases text and splits it into words, dropping punctuation and markdown symbols.
func words(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
	if len(f) > maxWords {
		f = f[:maxWords]
	}
	return f
}

// KeptPercent is the share of the draft's words that appear, in order, in the sent reply: the longest common
// subsequence of the two word lists over the draft's length. Edits and deletions lower it; added text doesn't.
func KeptPercent(draft, sent string) int {
	d, s := words(draft), words(sent)
	if len(d) == 0 {
		return 0
	}
	prev := make([]int, len(s)+1)
	cur := make([]int, len(s)+1)
	for i := 1; i <= len(d); i++ {
		for j := 1; j <= len(s); j++ {
			switch {
			case d[i-1] == s[j-1]:
				cur[j] = prev[j-1] + 1
			case prev[j] >= cur[j-1]:
				cur[j] = prev[j]
			default:
				cur[j] = cur[j-1]
			}
		}
		prev, cur = cur, prev
	}
	return (prev[len(s)]*100 + len(d)/2) / len(d)
}
