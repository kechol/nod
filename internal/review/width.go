package review

import (
	"strings"
	"unicode"
)

// cut shortens t to width terminal columns, ending it with "…" when it was
// longer. A width of 0 or less leaves t whole.
func cut(t string, width int) string {
	if width <= 0 || columns(t) <= width {
		return t
	}
	var b strings.Builder
	used := 0
	for _, r := range t {
		w := runeColumns(r)
		if used+w > width-1 {
			break
		}
		b.WriteRune(r)
		used += w
	}
	return b.String() + "…"
}

func columns(t string) int {
	n := 0
	for _, r := range t {
		n += runeColumns(r)
	}
	return n
}

// runeColumns approximates the columns a terminal gives r: two for East Asian
// wide and fullwidth characters, none for combining marks, one otherwise.
func runeColumns(r rune) int {
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
		return 0
	}
	for _, w := range wideRanges {
		if r >= w[0] && r <= w[1] {
			return 2
		}
	}
	return 1
}

var wideRanges = [][2]rune{
	{0x1100, 0x115F},   // Hangul Jamo initials
	{0x2E80, 0x303E},   // CJK radicals, punctuation
	{0x3041, 0x33FF},   // Hiragana, Katakana, CJK compatibility
	{0x3400, 0x4DBF},   // CJK extension A
	{0x4E00, 0x9FFF},   // CJK unified ideographs
	{0xA000, 0xA4CF},   // Yi
	{0xAC00, 0xD7A3},   // Hangul syllables
	{0xF900, 0xFAFF},   // CJK compatibility ideographs
	{0xFE30, 0xFE4F},   // CJK compatibility forms
	{0xFF00, 0xFF60},   // fullwidth forms
	{0xFFE0, 0xFFE6},   // fullwidth signs
	{0x1F300, 0x1F64F}, // pictographs, emoticons
	{0x1F900, 0x1F9FF}, // supplemental pictographs
	{0x20000, 0x3FFFD}, // CJK extensions B and later
}

// padRight and padLeft pad t with spaces to n columns.
func padRight(t string, n int) string {
	return t + strings.Repeat(" ", max(0, n-columns(t)))
}

func padLeft(t string, n int) string {
	return strings.Repeat(" ", max(0, n-columns(t))) + t
}
