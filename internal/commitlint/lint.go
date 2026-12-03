package commitlint

import (
	"fmt"
	"slices"
	"strings"
)

// Rule names, matching commitlint's.
const (
	RuleBodyLeadingBlank   = "body-leading-blank"
	RuleFooterLeadingBlank = "footer-leading-blank"
	RuleHeaderMaxLength    = "header-max-length"
	RuleScopeCase          = "scope-case"
	RuleSubjectCase        = "subject-case"
	RuleSubjectEmpty       = "subject-empty"
	RuleSubjectFullStop    = "subject-full-stop"
	RuleTypeCase           = "type-case"
	RuleTypeEmpty          = "type-empty"
	RuleTypeEnum           = "type-enum"
)

// DefaultHeaderMaxLength is the longest header the default rules allow.
const DefaultHeaderMaxLength = 150

// DefaultTypes returns the commit types allowed when the caller has no list of
// its own.
func DefaultTypes() []string {
	return []string{
		"build", "chore", "ci", "docs", "feat", "fix", "perf", "refactor",
		"revert", "style", "test", "locale", "toc",
	}
}

// Rules configures Lint. Types and scopes must always be lower case, a type and
// a subject are always required, and missing blank lines before the body and
// footer are always warnings.
type Rules struct {
	// Types lists the allowed commit types.
	Types []string
	// HeaderMaxLength is counted in UTF-16 code units; 0 means no limit.
	HeaderMaxLength int
	// ForbiddenSubjectCases lists the cases a subject must not be written in.
	ForbiddenSubjectCases []Case
	// SubjectFullStop is the character a header must not end with; "" allows
	// any.
	SubjectFullStop string
	// IgnoreGenerated accepts messages that tools write, such as merges,
	// "Revert ...", "fixup! ..." and bare version numbers.
	IgnoreGenerated bool
}

// DefaultRules returns WBT's rules, allowing types, or DefaultTypes when none
// are given.
func DefaultRules(types ...string) Rules {
	if len(types) == 0 {
		types = DefaultTypes()
	}
	return Rules{
		Types:                 slices.Clone(types),
		HeaderMaxLength:       DefaultHeaderMaxLength,
		ForbiddenSubjectCases: []Case{SentenceCase, StartCase, PascalCase, UpperCase},
		SubjectFullStop:       ".",
		IgnoreGenerated:       true,
	}
}

// Problem is one broken rule.
type Problem struct {
	Rule    string
	Message string
}

func (p Problem) String() string {
	return fmt.Sprintf("%s [%s]", p.Message, p.Rule)
}

// Result is the outcome of linting one message.
type Result struct {
	Message  Message
	Errors   []Problem
	Warnings []Problem
	// Ignored reports that no rules ran, because the message is empty or
	// generated.
	Ignored bool
}

// Valid reports whether the message has no errors. Warnings are allowed.
func (r Result) Valid() bool {
	return len(r.Errors) == 0
}

// check returns why a message breaks a rule, or "" when it does not.
type check struct {
	rule string
	run  func(Rules, Message) string
}

var errorChecks = []check{
	{RuleHeaderMaxLength, headerMaxLength},
	{RuleScopeCase, scopeCase},
	{RuleSubjectCase, subjectCase},
	{RuleSubjectEmpty, subjectEmpty},
	{RuleSubjectFullStop, subjectFullStop},
	{RuleTypeCase, typeCase},
	{RuleTypeEmpty, typeEmpty},
	{RuleTypeEnum, typeEnum},
}

var warningChecks = []check{
	{RuleBodyLeadingBlank, bodyLeadingBlank},
	{RuleFooterLeadingBlank, footerLeadingBlank},
}

// Lint parses message and applies rules to it.
func Lint(message string, rules Rules) Result {
	result := Result{Message: Parse(message)}
	if skipped(message, rules) {
		result.Ignored = true
		return result
	}
	result.Errors = apply(errorChecks, rules, result.Message)
	result.Warnings = apply(warningChecks, rules, result.Message)
	return result
}

// skipped reports whether message is exempt from the rules. A message of only
// blank space is not exempt, although an empty one is.
func skipped(message string, rules Rules) bool {
	if message == "" || (rules.IgnoreGenerated && isGenerated(message)) {
		return true
	}
	// Nothing, or a single blank line, is left once gpg output is dropped.
	lines := messageLines(message)
	return strings.Trim(message, "\r\n") != "" && (len(lines) == 0 || slices.Equal(lines, []string{""}))
}

func apply(checks []check, rules Rules, m Message) []Problem {
	var problems []Problem
	for _, c := range checks {
		if reason := c.run(rules, m); reason != "" {
			problems = append(problems, Problem{Rule: c.rule, Message: reason})
		}
	}
	return problems
}

func headerMaxLength(r Rules, m Message) string {
	length := utf16Len(m.Header)
	if r.HeaderMaxLength <= 0 || (m.Header != "" && length <= r.HeaderMaxLength) {
		return ""
	}
	return fmt.Sprintf("header must not be longer than %d characters, current length is %d", r.HeaderMaxLength, length)
}

func scopeCase(_ Rules, m Message) string {
	if m.Scope == "" {
		return ""
	}
	for _, segment := range scopeDelimiter.Split(m.Scope, -1) {
		if !inCase(segment, lowerCase) {
			return "scope must be lower-case"
		}
	}
	return ""
}

func subjectCase(r Rules, m Message) string {
	if !startsWithCasedLetter(m.Subject) {
		return ""
	}
	var matched []string
	for _, c := range r.ForbiddenSubjectCases {
		if inCase(m.Subject, c) {
			matched = append(matched, string(c))
		}
	}
	if len(matched) == 0 {
		return ""
	}
	return "subject must not be " + strings.Join(matched, ", ")
}

func subjectEmpty(_ Rules, m Message) string {
	if m.Subject != "" {
		return ""
	}
	return "subject may not be empty"
}

// subjectFullStop looks at the end of the header. An ellipsis is allowed, as is
// a header ending at its first colon.
func subjectFullStop(r Rules, m Message) string {
	if r.SubjectFullStop == "" || !strings.HasSuffix(m.Header, r.SubjectFullStop) {
		return ""
	}
	colon := strings.Index(m.Header, ":")
	if strings.HasSuffix(m.Header, "...") || (colon > 0 && colon == len(m.Header)-1) {
		return ""
	}
	return "subject may not end with full stop"
}

func typeCase(_ Rules, m Message) string {
	if m.Type == "" || inCase(m.Type, lowerCase) {
		return ""
	}
	return "type must be lower-case"
}

func typeEmpty(_ Rules, m Message) string {
	if m.Type != "" {
		return ""
	}
	return "type may not be empty"
}

func typeEnum(r Rules, m Message) string {
	if m.Type == "" || slices.Contains(r.Types, m.Type) {
		return ""
	}
	return fmt.Sprintf("type must be one of [%s]", strings.Join(r.Types, ", "))
}

func bodyLeadingBlank(_ Rules, m Message) string {
	if m.Body == "" {
		return ""
	}
	if lines := lineBreak.Split(m.Raw, -1); len(lines) > 1 && lines[1] == "" {
		return ""
	}
	return "body must have leading blank line"
}

// footerLeadingBlank checks the line before the first line of the raw message
// that equals the footer's first line, as commitlint does.
func footerLeadingBlank(_ Rules, m Message) string {
	if m.Footer == "" {
		return ""
	}
	lines := lineBreak.Split(m.Raw, -1)
	first := lineBreak.Split(m.Footer, 2)[0]
	before := slices.Index(lines, first) - 1
	if before < 0 {
		// A negative index counts from the end, as in JavaScript's slice.
		before = max(len(lines)+before, 0)
	}
	if lines[before] == "" {
		return ""
	}
	return "footer must have leading blank line"
}
