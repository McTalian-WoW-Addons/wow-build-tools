package commitlint

import (
	"regexp"
	"strings"
)

var (
	quoted         = regexp.MustCompile("`.*?`|\".*?\"|'.*?'")
	scopeDelimiter = regexp.MustCompile(`/|\\|, ?`)
)

// isLowerCase reports whether text has no upper case letters. Quoted parts are
// left out, as they can hold names, and text starting with a digit passes.
func isLowerCase(text string) bool {
	text = strings.TrimSpace(quoted.ReplaceAllString(text, ""))
	if text != "" && text[0] >= '0' && text[0] <= '9' {
		return true
	}
	return strings.ToLower(text) == text
}
