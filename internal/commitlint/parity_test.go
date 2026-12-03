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

// bangDifferences are the only cases where Lint is meant to differ from the
// Node setup, all of them about the "!" breaking marker.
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
	"bang nested scope":  {},

	// Node parses these headers but its subject-exclamation-mark pattern
	// matches across the scope and subject.
	"bang then paren":  {},
	"bang later paren": {},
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
		wantErrors, wantWarnings = append([]string{}, diff.errors...), append([]string{}, diff.warnings...)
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
}
