package repo

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// versionTagPattern splits a tag such as "v1.2.3-rc1+build" into its dotted
// numbers, pre-release suffix and build metadata.
var versionTagPattern = regexp.MustCompile(`^[vV]?(\d+(?:\.\d+)*)([^+]*)(\+.*)?$`)

// digitRuns splits a string into alternating runs of digits and other text.
var digitRuns = regexp.MustCompile(`\d+|\D+`)

type tagVersion struct {
	numbers []string
	suffix  string
	build   string
}

func parseTagVersion(name string) (tagVersion, bool) {
	match := versionTagPattern.FindStringSubmatch(name)
	if match == nil {
		return tagVersion{}, false
	}
	return tagVersion{numbers: strings.Split(match[1], "."), suffix: match[2], build: match[3]}, true
}

func isVersionTag(name string) bool {
	_, ok := parseTagVersion(name)
	return ok
}

// compareDigits compares two runs of digits by value, however long they are.
func compareDigits(a, b string) int {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
}

func isDigits(s string) bool {
	return s != "" && s[0] >= '0' && s[0] <= '9'
}

// compareNatural compares text ignoring case and reading digits as numbers, so
// that "rc2" is lower than "rc10".
func compareNatural(a, b string) int {
	return slices.CompareFunc(
		digitRuns.FindAllString(strings.ToLower(a), -1),
		digitRuns.FindAllString(strings.ToLower(b), -1),
		func(x, y string) int {
			if isDigits(x) && isDigits(y) {
				return compareDigits(x, y)
			}
			return strings.Compare(x, y)
		})
}

// compareSuffixes orders any pre-release suffix below no suffix at all.
func compareSuffixes(a, b string) int {
	if (a == "") != (b == "") {
		return cmp.Compare(len(b), len(a))
	}
	return compareNatural(a, b)
}

// compareTagNames orders tag names from oldest to newest and accepts any name.
// Tags that are not versions are older than every version. "v2" is older than
// "v2.0.0", so that tags with the same leading numbers order consistently.
func compareTagNames(a, b string) int {
	verA, okA := parseTagVersion(a)
	verB, okB := parseTagVersion(b)
	switch {
	case okA && okB:
		return cmp.Or(
			slices.CompareFunc(verA.numbers, verB.numbers, compareDigits),
			compareSuffixes(verA.suffix, verB.suffix),
			compareNatural(verA.build, verB.build),
			strings.Compare(a, b),
		)
	case okA:
		return 1
	case okB:
		return -1
	default:
		return cmp.Or(compareNatural(a, b), strings.Compare(a, b))
	}
}
