package release

import (
	"regexp"
	"strings"
)

var (
	htmlCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	fencedCodeRe  = regexp.MustCompile("(?ms)^[ \t]*(?:```.*?(?:^[ \t]*```|\\z)|~~~.*?(?:^[ \t]*~~~|\\z))")
	inlineCodeRe  = regexp.MustCompile("`[^`\n]*`")
	// colonRe finds "Closes: #1", which GitHub accepts. "fix:" is left alone,
	// since it starts commit headers.
	colonRe = regexp.MustCompile(`(?i)\b(closes|closed|close|fixes|fixed|resolves|resolved|resolve):[ \t]+#`)
	// punctuatedRe finds a reference ending a sentence, which the notes parser
	// passes over.
	punctuatedRe = regexp.MustCompile(`(#\d+)[.!?:]+(\s|$)`)
	// listSeparatorRe matches what may stand between the references that one
	// closing keyword applies to.
	listSeparatorRe = regexp.MustCompile(`(?i)^[\s,]*(?:and\s+)?$`)
)

// closingReferences returns the references that a commit message or pull
// request body closes. It is stricter than the release notes, which list every
// reference after a closing keyword: commenting that an issue is resolved needs
// the keyword to be a word of its own with the reference right after it. Code
// and HTML comments are examples and templates, so they do not count.
func closingReferences(text string) []reference {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	for _, re := range []*regexp.Regexp{htmlCommentRe, fencedCodeRe, inlineCodeRe} {
		text = re.ReplaceAllString(text, " ")
	}
	text = colonRe.ReplaceAllString(text, "$1 #")
	text = punctuatedRe.ReplaceAllString(text, "$1$2")
	var refs []reference
	for _, r := range parseFooters(text).refs {
		if r.closes {
			refs = append(refs, r)
		}
	}
	return refs
}
