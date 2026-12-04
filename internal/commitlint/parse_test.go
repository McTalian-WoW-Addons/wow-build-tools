package commitlint

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParse(t *testing.T) {
	message := "feat(toc)!: drop a thing\n\nSome body.\n\nMore body.\n\n" +
		"BREAKING CHANGE: the thing is gone\nuse the other one\nCloses #12\nSigned-off-by: A\n"
	m := Parse(message)

	assert.Equal(t, message, m.Raw)
	assert.Equal(t, "feat(toc)!: drop a thing", m.Header)
	assert.Equal(t, "feat", m.Type)
	assert.Equal(t, "toc", m.Scope)
	assert.Equal(t, "drop a thing", m.Subject)
	assert.Equal(t, "Some body.\n\nMore body.", m.Body)
	assert.Equal(t, "BREAKING CHANGE: the thing is gone\nuse the other one\nCloses #12\nSigned-off-by: A", m.Footer)
	assert.Equal(t, []Footer{
		{Token: "BREAKING CHANGE", Value: "the thing is gone\nuse the other one"},
		{Token: "Closes", Value: "#12"},
		{Token: "Signed-off-by", Value: "A"},
	}, m.Footers)
	assert.True(t, m.Bang)
	assert.True(t, m.Breaking())
}

func TestParseEmpty(t *testing.T) {
	assert.Equal(t, Message{}, Parse(""))
	assert.Equal(t, Message{Raw: "\n\n"}, Parse("\n\n"))
}

func TestParseUnconventionalHeader(t *testing.T) {
	m := Parse("Update the thing")
	assert.Equal(t, "Update the thing", m.Header)
	assert.Empty(t, m.Type)
	assert.Empty(t, m.Subject)
	assert.False(t, m.Breaking())
}

func TestBreaking(t *testing.T) {
	tests := []struct {
		message string
		want    bool
	}{
		{"feat: x", false},
		{"feat!: x", true},
		{"feat(api)!: x", true},
		{"feat(a(b))!: x", true},
		{"!: x", true},
		{"feat: x!", false},
		// semantic-release reads this one as a marker.
		{"fix(x): handle (y)!: z", false},
		{"feat: x\n\nBREAKING CHANGE: y", true},
		{"feat: x\n\nBREAKING-CHANGE: y", true},
		{"feat: x\nBREAKING CHANGE: y", true},
		{"feat: x\r\n\r\nBREAKING CHANGE: y", true},
		{"feat: x\n\nbody\n\nRefs: #1\nBREAKING-CHANGE: y", true},
		{"feat: x\n\nbreaking change: y", true},
		{"feat: x\n\n  Breaking-Change: y", true},
		{"feat: x\n\nBREAKING CHANGE y", true},
		{"feat: x\n\nBREAKING-CHANGE y", true},
		{"feat: x\n\n* BREAKING CHANGE: y", true},
		{"feat: x\n\n| BREAKING CHANGE: y", true},
		{"feat: x\n\nBREAKING CHANGE:", true},
		{"feat: x\nbreaking change in the parser", true},
		{"Update the thing\n\nBREAKING CHANGE: y", true},
		{"feat: x\n\nBREAKING CHANGE", false},
		{"feat: x\n\nBREAKING CHANGES: y", false},
		{"feat: x\n\nthis is not a BREAKING CHANGE: y", false},
		{"feat: x\n\n---------\n\nBREAKING CHANGE: y", false},
		{"feat: x\n\nBREAKING CHANGE: y\n\n---------", true},
		{"feat: x\n\n--\nBREAKING CHANGE: y", true},
		{"BREAKING CHANGE: y", false},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, Parse(tt.message).Breaking(), "%q", tt.message)
	}
}
