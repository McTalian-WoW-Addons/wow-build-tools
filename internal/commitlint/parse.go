package commitlint

import (
	"regexp"
	"slices"
	"strings"
)

// Footer is a git-trailer style footer, such as "Closes #1" or
// "BREAKING CHANGE: gone".
type Footer struct {
	Token string
	Value string
}

// Message is a parsed conventional commit message. Parts that are absent, or
// that the header does not provide, are empty.
type Message struct {
	// Raw is the message as given.
	Raw     string
	Header  string
	Type    string
	Scope   string
	Subject string
	Body    string
	// Footer is the text of the footer section. It starts at the first line
	// that looks like a trailer or a breaking change note and runs to the end.
	Footer  string
	Footers []Footer
	// Bang reports a "!" before the header's colon.
	Bang bool

	breakingFooter bool
}

// Breaking reports whether the message marks a breaking change, with "!" in
// the header or with a "BREAKING CHANGE:" or "BREAKING-CHANGE:" footer.
func (m Message) Breaking() bool {
	return m.Bang || m.breakingFooter
}

var (
	plainHeader = regexp.MustCompile(`^(\w*)(?:\((.*)\))?: (.*)$`)
	// bangHeader is tried before plainHeader. Excluding parentheses from the
	// scope keeps a "(x)!: " later in the subject from reading as the marker.
	bangHeader = regexp.MustCompile(`^(\w*)(?:\(([^()]*)\))?!: (.*)$`)
	// nestedBangHeader is tried last, for scopes that contain parentheses.
	nestedBangHeader = regexp.MustCompile(`^(\w*)(?:\((.*)\))?!: (.*)$`)

	noteLine = regexp.MustCompile(`^[\s|*]*(?i:BREAKING CHANGE)[:\s]`)
	// trailerLine also matches body prose such as "Note: this", which then
	// starts the footer section, as it does in commitlint.
	trailerLine = regexp.MustCompile(`^\s*(?:(?i:BREAKING CHANGE)|[\w-]+)(?::\s+|\s+#).+`)

	footerStart    = regexp.MustCompile(`^(BREAKING[ -]CHANGE|[\w-]+)(?::(?:[ \t]+|$)| (#))(.*)$`)
	breakingMarker = regexp.MustCompile(`^BREAKING[ -]CHANGE:`)
	lineBreak      = regexp.MustCompile(`\r?\n`)
)

// Parse splits a commit message into its parts. It never fails: a header that
// is not "type(scope)!: subject" leaves Type, Scope and Subject empty.
func Parse(message string) Message {
	m := Message{Raw: message}
	lines := messageLines(message)
	if len(lines) == 0 {
		return m
	}
	m.Header = lines[0]
	m.parseHeader()

	rest := lines[1:]
	start := footerIndex(rest)
	m.Body = joinSection(rest[:start])
	m.Footer = joinSection(rest[start:])
	m.Footers = parseFooters(rest[start:])
	m.breakingFooter = slices.ContainsFunc(rest, breakingMarker.MatchString)
	return m
}

func (m *Message) parseHeader() {
	for _, pattern := range []*regexp.Regexp{bangHeader, plainHeader, nestedBangHeader} {
		parts := pattern.FindStringSubmatch(m.Header)
		if parts == nil {
			continue
		}
		m.Type, m.Scope, m.Subject = parts[1], parts[2], parts[3]
		m.Bang = pattern != plainHeader
		return
	}
}

// messageLines splits the message, dropping surrounding blank lines.
func messageLines(message string) []string {
	trimmed := strings.Trim(message, "\r\n")
	if trimmed == "" {
		return nil
	}
	return lineBreak.Split(trimmed, -1)
}

// footerIndex returns where the footer section starts, or len(lines).
func footerIndex(lines []string) int {
	i := slices.IndexFunc(lines, func(line string) bool {
		return noteLine.MatchString(line) || trailerLine.MatchString(line)
	})
	if i < 0 {
		return len(lines)
	}
	return i
}

func joinSection(lines []string) string {
	return strings.Trim(strings.Join(lines, "\n"), "\r\n")
}

// parseFooters reads trailers from the footer section. A line that does not
// start a trailer continues the previous one.
func parseFooters(lines []string) []Footer {
	var footers []Footer
	for _, line := range lines {
		if parts := footerStart.FindStringSubmatch(line); parts != nil {
			footers = append(footers, Footer{Token: parts[1], Value: parts[2] + parts[3]})
		} else if len(footers) > 0 {
			footers[len(footers)-1].Value += "\n" + line
		}
	}
	for i := range footers {
		footers[i].Value = strings.TrimRight(footers[i].Value, "\r\n")
	}
	return footers
}
