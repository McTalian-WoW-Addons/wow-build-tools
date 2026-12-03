package commitlint

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type outcome struct {
	errors   []string
	warnings []string
}

// lists returns the outcome in the form the recorded results use.
func (o outcome) lists() (errors, warnings []string) {
	return append([]string{}, o.errors...), append([]string{}, o.warnings...)
}

// bangDifferences are the cases where Lint differs from the Node setup because
// it accepts the "!" breaking marker.
//
// commitlint is run without config-angular's parser preset, so its parser does
// not know "!": the header yields no type or subject. config-angular then adds
// subject-exclamation-mark, which this package drops. Here the marker is
// accepted and the other rules apply to the parts around it.
var bangDifferences = map[string]outcome{
	"bang":             {},
	"bang scope":       {},
	"bang fix":         {},
	"bang locale":      {},
	"bang with footer": {},
	"bang revert":      {},
	"bang semver":      {},

	// Other rules now see the type, scope and subject.
	"bang unknown type":  {errors: []string{RuleTypeEnum}},
	"bang upper type":    {errors: []string{RuleTypeCase, RuleTypeEnum}},
	"bang upper scope":   {errors: []string{RuleScopeCase}},
	"bang title subject": {errors: []string{RuleSubjectCase}},
	"bang full stop":     {errors: []string{RuleSubjectFullStop}},
	"bang empty subject": {errors: []string{RuleSubjectEmpty}},
	"bang no type":       {errors: []string{RuleTypeEmpty}},

	// Parentheses around the marker. Node rejects all of these with
	// subject-exclamation-mark, whose pattern can match across scope and subject.
	"bang nested scope": {},
	"bang then paren":   {},
	"bang later paren":  {},
}

// simplifications are the cases where Lint differs because it does not copy
// JavaScript behavior or parser quirks that real commit messages do not depend
// on.
var simplifications = map[string]struct {
	reason string
	want   outcome
}{
	"subject 57 ǅ title":    {"a title case digraph counts as capitalized", outcome{errors: []string{RuleSubjectCase}}},
	"subject 58 ǈ":          {"a title case digraph counts as capitalized", outcome{errors: []string{RuleSubjectCase}}},
	"subject 73 𝐚𝐝𝐝":        {"a lower case letter outside the BMP is not capitalized", outcome{}},
	"subject 75 𐐨":          {"a lower case letter outside the BMP is not capitalized", outcome{}},
	"subject 77 ĸ k":        {"a lower case letter with no upper case form is not capitalized", outcome{}},
	"header astral 152":     {"header length counts characters, not UTF-16 code units", outcome{}},
	"lone cr":               {"a lone carriage return does not break the header pattern", outcome{}},
	"footer equals header":  {"the footer line is looked for after the header", outcome{warnings: []string{RuleBodyLeadingBlank}}},
	"semver huge":           {"version numbers have no size limit", outcome{}},
	"gpg lines":             {"gpg output is not filtered out", outcome{errors: []string{RuleSubjectCase, RuleTypeEnum}, warnings: []string{RuleFooterLeadingBlank}}},
	"only gpg":              {"gpg output is not filtered out", outcome{errors: []string{RuleSubjectCase, RuleTypeEnum}}},
	"gpg then blank":        {"gpg output is not filtered out", outcome{errors: []string{RuleTypeEnum}}},
	"gpg around blank":      {"gpg output is not filtered out", outcome{errors: []string{RuleTypeEnum}}},
	"gpg around two blanks": {"gpg output is not filtered out", outcome{errors: []string{RuleTypeEnum}}},
}

type nodeCase struct {
	Name     string   `json:"name"`
	Message  string   `json:"message"`
	Throws   bool     `json:"throws"`
	Errors   []string `json:"errors"`
	Warnings []string `json:"warnings"`
}

func loadNodeCases(t *testing.T) []nodeCase {
	t.Helper()
	data, err := os.ReadFile("testdata/node_results.json")
	require.NoError(t, err)
	var recorded struct {
		Cases []nodeCase `json:"cases"`
	}
	require.NoError(t, json.Unmarshal(data, &recorded))
	require.NotEmpty(t, recorded.Cases)
	return recorded.Cases
}

func ruleNames(problems []Problem) []string {
	names := []string{}
	for _, p := range problems {
		names = append(names, p.Rule)
	}
	slices.Sort(names)
	return names
}

func assertParity(t *testing.T, c nodeCase) {
	t.Helper()
	result := Lint(c.Message, DefaultRules())
	if c.Throws {
		assert.False(t, result.Valid(), "Node rejects this message")
		return
	}
	wantErrors, wantWarnings := c.Errors, c.Warnings
	if diff, ok := bangDifferences[c.Name]; ok {
		require.Contains(t, c.Errors, "subject-exclamation-mark", "not a \"!\" difference")
		wantErrors, wantWarnings = diff.lists()
	}
	if diff, ok := simplifications[c.Name]; ok {
		wantErrors, wantWarnings = diff.want.lists()
		require.False(t, slices.Equal(c.Errors, wantErrors) && slices.Equal(c.Warnings, wantWarnings),
			"listed as a difference but matches Node")
	}
	assert.Equal(t, wantErrors, ruleNames(result.Errors), "errors for %q", c.Message)
	assert.Equal(t, wantWarnings, ruleNames(result.Warnings), "warnings for %q", c.Message)
}

func TestParityWithNode(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range loadNodeCases(t) {
		seen[c.Name] = true
		t.Run(c.Name, func(t *testing.T) { assertParity(t, c) })
	}
	for name := range bangDifferences {
		assert.True(t, seen[name], "difference %q has no recorded case", name)
	}
	for name := range simplifications {
		assert.True(t, seen[name], "difference %q has no recorded case", name)
	}
}
