package commitlint

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// generatedPatterns are commitlint's default ignores. They see the message with
// every line terminator normalized to "\n".
var generatedPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?m)^((Merge pull request)|(Merge (.*?) into (.*?)|(Merge branch (.*?)))\n*$)`),
	regexp.MustCompile(`(?m)^(Merge tag (.*?))\n*$`),
	regexp.MustCompile(`^[Rr]evert `),
	regexp.MustCompile(`^[Rr]eapply `),
	regexp.MustCompile(`^(amend|fixup|squash)!`),
	regexp.MustCompile(`^(Merged (.*?)(in|into) (.*)|Merged PR (.*): (.*))`),
	regexp.MustCompile(`^Merge remote-tracking branch`),
	regexp.MustCompile(`^Automatic merge`),
	regexp.MustCompile(`^Auto-merged (.*?) into (.*)`),
}

var (
	lineTerminators = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n")
	choreHeader     = regexp.MustCompile(`^chore(\([^)]+\))?:`)
	skipCIBrackets  = regexp.MustCompile(`(?i)\[(skip|ci)(-|` + space + `)(ci|skip)\]`)
	skipCIParens    = regexp.MustCompile(`(?i)\((skip|ci)(-|` + space + `)(ci|skip)\)`)
	semverPattern   = regexp.MustCompile(`^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
		`(?:-(?:\d*[a-zA-Z-][a-zA-Z0-9-]*|0|[1-9]\d*)(?:\.(?:\d*[a-zA-Z-][a-zA-Z0-9-]*|0|[1-9]\d*))*)?` +
		`(?:\+[a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)*)?$`)
)

// Limits node-semver puts on a version.
const (
	maxVersionLength = 256
	maxSafeInteger   = 1<<53 - 1
)

// isGenerated reports whether a tool wrote the message.
func isGenerated(message string) bool {
	text := lineTerminators.Replace(strings.TrimRightFunc(message, isSpace))
	matches := func(p *regexp.Regexp) bool { return p.MatchString(text) }
	return slices.ContainsFunc(generatedPatterns, matches) || isVersion(message)
}

// isVersion reports whether the first line is a version number, optionally as a
// chore commit and with a skip-CI marker.
func isVersion(message string) bool {
	line, _, _ := strings.Cut(message, "\n")
	line = choreHeader.ReplaceAllString(line, "")
	line = removeFirst(skipCIBrackets, line)
	line = strings.TrimFunc(removeFirst(skipCIParens, line), isSpace)
	parts := semverPattern.FindStringSubmatch(line)
	if parts == nil || len(line) > maxVersionLength {
		return false
	}
	return !slices.ContainsFunc(parts[1:], func(number string) bool {
		n, err := strconv.ParseUint(number, 10, 64)
		return err != nil || n > maxSafeInteger
	})
}

func removeFirst(p *regexp.Regexp, s string) string {
	if loc := p.FindStringIndex(s); loc != nil {
		return s[:loc[0]] + s[loc[1]:]
	}
	return s
}
