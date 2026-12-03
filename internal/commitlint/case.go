package commitlint

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

// Case names a way of writing text, as commitlint defines it.
type Case string

// The cases a subject can be forbidden to use.
const (
	// SentenceCase is text whose first character is already upper case.
	SentenceCase Case = "sentence-case"
	// StartCase is Every Word Capitalized, separated by single spaces.
	StartCase Case = "start-case"
	// PascalCase is WordsJoinedAndCapitalized.
	PascalCase Case = "pascal-case"
	// UpperCase is text with nothing left to upper case.
	UpperCase Case = "upper-case"

	lowerCase Case = "lower-case"
)

var converters = map[Case]func(string) string{
	SentenceCase: upperFirst,
	StartCase:    toStartCase,
	PascalCase:   toPascalCase,
	UpperCase:    toUpper,
	lowerCase:    toLower,
}

var (
	quoted         = regexp.MustCompile("`" + dot + "*?`" + `|"` + dot + `*?"|'` + dot + `*?'`)
	scopeDelimiter = regexp.MustCompile(`/|\\|, ?`)
)

// inCase reports whether text is written in c. Quoted parts are left out, as
// they can hold names. Text that converts to nothing, or to something starting
// with a digit, counts as being in every case. Unknown cases match nothing.
func inCase(text string, c Case) bool {
	convert, ok := converters[c]
	if !ok {
		return false
	}
	input := strings.TrimFunc(quoted.ReplaceAllString(text, ""), isSpace)
	out := convert(input)
	if out == "" || (out[0] >= '0' && out[0] <= '9') {
		return true
	}
	return out == input
}

// isSpace matches what JavaScript's trim removes.
func isSpace(r rune) bool {
	return r == '\ufeff' || (r != '\u0085' && unicode.IsSpace(r))
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func startsWithCasedLetter(s string) bool {
	if s == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(s)
	for r := first; ; {
		if unicode.In(r, unicode.Ll, unicode.Lu, unicode.Lt) {
			return true
		}
		if r = unicode.SimpleFold(r); r == first {
			return false
		}
	}
}

// toUpper and toLower apply full case mappings, so "ß" upper cases to "SS".
func toUpper(s string) string {
	return cases.Upper(language.Und).String(s)
}

func toLower(s string) string {
	return cases.Lower(language.Und).String(s)
}

// splitFirst separates the first character. Characters outside the Basic
// Multilingual Plane are never upper cased, because JavaScript sees only half
// of them.
func splitFirst(s string) (first, rest string) {
	_, size := utf8.DecodeRuneInString(s)
	return s[:size], s[size:]
}

func upperFirst(s string) string {
	first, rest := splitFirst(s)
	if utf16Len(first) == 1 {
		first = toUpper(first)
	}
	return first + rest
}

func capitalize(word string) string {
	first, rest := splitFirst(word)
	return upperFirst(first) + toLower(rest)
}

func toStartCase(s string) string {
	words := splitWords(strings.TrimFunc(normalizeForCase(s), isSpace))
	for i, word := range words {
		if word != toUpper(word) {
			words[i] = capitalize(word)
		}
	}
	return strings.Join(words, " ")
}

func toPascalCase(s string) string {
	words := splitWords(normalizeForCase(s))
	for i, word := range words {
		if i == 0 {
			words[i] = toLower(word)
		} else {
			words[i] = capitalize(word)
		}
	}
	return upperFirst(strings.Join(words, ""))
}

// deburred maps the Latin letters that do not decompose into ASCII and marks.
var deburred = strings.NewReplacer(
	"Æ", "Ae", "Ð", "D", "Ø", "O", "Þ", "Th", "ß", "ss", "æ", "ae", "ð", "d",
	"ø", "o", "þ", "th", "Đ", "D", "đ", "d", "Ħ", "H", "ħ", "h", "ı", "i",
	"Ĳ", "IJ", "ĳ", "ij", "ĸ", "k", "Ŀ", "L", "ŀ", "l", "Ł", "L", "ł", "l",
	"ŉ", "'n", "Ŋ", "N", "ŋ", "n", "Œ", "Oe", "œ", "oe", "Ŧ", "T", "ŧ", "t",
	"ſ", "s",
)

// normalizeForCase strips diacritics and apostrophes before splitting words.
func normalizeForCase(s string) string {
	s = strings.Map(func(r rune) rune {
		if (r >= '\u0300' && r <= '\u036f') || (r >= '\ufe20' && r <= '\ufe23') {
			return -1
		}
		return r
	}, norm.NFD.String(s))
	return strings.NewReplacer("'", "", "\u2019", "").Replace(deburred.Replace(s))
}

// wordScanners are tried in order at each position. Each returns the length of
// the word starting there, or 0. Together they reproduce es-toolkit's
// /\p{Lu}?\p{Ll}+|[0-9]+|\p{Lu}+(?!\p{Ll})|emoji|\p{L}+/.
var wordScanners = []func([]rune) int{
	scanCapitalized,
	func(r []rune) int { return run(r, isDigit) },
	scanUpper,
	func(r []rune) int { return min(run(r, isPictographic), 1) },
	func(r []rune) int { return run(r, unicode.IsLetter) },
}

func splitWords(s string) []string {
	var words []string
	for r := []rune(s); len(r) > 0; {
		n := 0
		for _, scan := range wordScanners {
			if n = scan(r); n > 0 {
				words = append(words, string(r[:n]))
				break
			}
		}
		r = r[max(n, 1):]
	}
	return words
}

// run returns how many leading runes satisfy is.
func run(r []rune, is func(rune) bool) int {
	if i := slices.IndexFunc(r, func(c rune) bool { return !is(c) }); i >= 0 {
		return i
	}
	return len(r)
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

func isPictographic(r rune) bool { return unicode.Is(pictographic, r) }

func scanCapitalized(r []rune) int {
	prefix := 0
	if unicode.IsUpper(r[0]) {
		prefix = 1
	}
	if lower := run(r[prefix:], unicode.IsLower); lower > 0 {
		return prefix + lower
	}
	return 0
}

// scanUpper takes a run of capitals, leaving the last one to start the next
// word when a lower case letter follows.
func scanUpper(r []rune) int {
	n := run(r, unicode.IsUpper)
	if n < len(r) && unicode.IsLower(r[n]) {
		return max(n-1, 0)
	}
	return n
}
