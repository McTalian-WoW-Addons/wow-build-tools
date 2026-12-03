package commitlint

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// generatedPatterns follow commitlint's default ignores.
var generatedPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?m)^((Merge pull request)|(Merge (.*?) into (.*?)|(Merge branch (.*?)))(?:\r?\n)*$)`),
	regexp.MustCompile(`(?m)^(Merge tag (.*?))(?:\r?\n)*$`),
	regexp.MustCompile(`^[Rr]evert `),
	regexp.MustCompile(`^[Rr]eapply `),
	regexp.MustCompile(`^(amend|fixup|squash)!`),
	regexp.MustCompile(`^(Merged (.*?)(in|into) (.*)|Merged PR (.*): (.*))`),
	regexp.MustCompile(`^Merge remote-tracking branch`),
	regexp.MustCompile(`^Automatic merge`),
	regexp.MustCompile(`^Auto-merged (.*?) into (.*)`),
}

var (
	choreHeader   = regexp.MustCompile(`^chore(\([^)]+\))?:`)
	skipCIMarker  = regexp.MustCompile(`(?i)\[(skip|ci)[-\s](ci|skip)\]|\((skip|ci)[-\s](ci|skip)\)`)
	semverPattern = regexp.MustCompile(`^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
		`(?:-(?:\d*[a-zA-Z-][a-zA-Z0-9-]*|0|[1-9]\d*)(?:\.(?:\d*[a-zA-Z-][a-zA-Z0-9-]*|0|[1-9]\d*))*)?` +
		`(?:\+[a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)*)?$`)
)

// isGenerated reports whether a tool wrote the message.
func isGenerated(message string) bool {
	text := strings.TrimRightFunc(message, unicode.IsSpace)
	matches := func(p *regexp.Regexp) bool { return p.MatchString(text) }
	return slices.ContainsFunc(generatedPatterns, matches) || isVersion(text)
}

// isVersion reports whether the first line is a version number, optionally as a
// chore commit and with a skip-CI marker.
func isVersion(message string) bool {
	line, _, _ := strings.Cut(message, "\n")
	line = skipCIMarker.ReplaceAllString(choreHeader.ReplaceAllString(line, ""), "")
	return semverPattern.MatchString(strings.TrimSpace(line))
}
