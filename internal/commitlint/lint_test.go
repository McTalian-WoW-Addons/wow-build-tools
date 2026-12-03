package commitlint

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDefaultRulesTypes(t *testing.T) {
	assert.Equal(t, DefaultTypes(), DefaultRules().Types)

	types := []string{"feat"}
	rules := DefaultRules(types...)
	types[0] = "changed"
	assert.Equal(t, []string{"feat"}, rules.Types)

	assert.True(t, Lint("feat: x", rules).Valid())
	assert.Equal(t, []Problem{{Rule: RuleTypeEnum, Message: "type must be one of [feat]"}},
		Lint("fix: x", rules).Errors)
}

func TestResultSeparatesWarnings(t *testing.T) {
	result := Lint("fix: x\nbody\nCloses: #1", DefaultRules())
	assert.True(t, result.Valid())
	assert.False(t, result.Ignored)
	assert.Equal(t, []string{RuleBodyLeadingBlank, RuleFooterLeadingBlank}, ruleNames(result.Warnings))
	assert.Equal(t, "body must have leading blank line [body-leading-blank]", result.Warnings[0].String())
}

func TestProblemMessages(t *testing.T) {
	result := Lint("Feat(API): "+strings.Repeat("A", 150)+".", DefaultRules("feat"))
	var got []string
	for _, p := range result.Errors {
		got = append(got, p.String())
	}
	assert.Equal(t, []string{
		"header must not be longer than 150 characters, current length is 162 [header-max-length]",
		"scope must be lower-case [scope-case]",
		"subject must not be sentence-case, upper-case [subject-case]",
		"subject may not end with full stop [subject-full-stop]",
		"type must be lower-case [type-case]",
		"type must be one of [feat] [type-enum]",
	}, got)
}

func TestRulesCanBeRelaxed(t *testing.T) {
	rules := Rules{Types: []string{"feat"}}
	assert.True(t, Lint("feat: Add "+strings.Repeat("a", 200)+".", rules).Valid())

	merge := Lint("Merge branch 'main'", rules)
	assert.False(t, merge.Valid())
	assert.False(t, merge.Ignored)
	assert.True(t, Lint("Merge branch 'main'", DefaultRules()).Ignored)
}

func TestUnknownCaseMatchesNothing(t *testing.T) {
	rules := DefaultRules()
	rules.ForbiddenSubjectCases = []Case{"snake-case"}
	assert.True(t, Lint("feat: Add a thing", rules).Valid())
}
