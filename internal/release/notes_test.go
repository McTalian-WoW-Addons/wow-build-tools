package release

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testRepo = Repo{Host: "https://github.com", Owner: "o", Name: "r"}

// testdata/notes.golden.txt is the output of
// @semantic-release/release-notes-generator 14.1.1, with .releaserc.json's
// options, for the commits in testdata/notes_commits.json.
func TestRenderNotesMatchesSemanticRelease(t *testing.T) {
	data, err := os.ReadFile("testdata/notes_commits.json")
	require.NoError(t, err)
	var entries []Entry
	require.NoError(t, json.Unmarshal(data, &entries))
	want, err := os.ReadFile("testdata/notes.golden.txt")
	require.NoError(t, err)

	got := RenderNotes(DefaultConfig(), entries, NotesOptions{
		Version: "2.0.0", PreviousTag: "v1.0.0", CurrentTag: "v2.0.0", Repo: testRepo, Date: "2026-01-02",
	})

	assert.Equal(t, string(want), got)
}

func TestRenderNotesFirstReleaseHasNoCompareLink(t *testing.T) {
	got := RenderNotes(DefaultConfig(), []Entry{{Type: "feat", Description: "a", Message: "feat: a"}},
		NotesOptions{Version: "1.0.0", CurrentTag: "v1.0.0", Repo: testRepo, Date: "2026-01-02"})

	assert.Equal(t, "## 1.0.0 (2026-01-02)\n\n### ✨ Features\n\n* a\n", got)
}

func TestParseRepo(t *testing.T) {
	for _, remote := range []string{
		"https://github.com/o/r.git",
		"https://x-access-token:secret@github.com/o/r",
		"git@github.com:o/r.git",
		"ssh://git@github.com:22/o/r.git\n",
	} {
		got, err := ParseRepo(remote)
		require.NoError(t, err, remote)
		assert.Equal(t, testRepo, got, remote)
	}

	got, err := ParseRepo("http://git.example:8080/group/sub/r.git")
	require.NoError(t, err)
	assert.Equal(t, Repo{Host: "http://git.example:8080", Owner: "group/sub", Name: "r"}, got)

	for _, remote := range []string{"", "/tmp/repo", "https://github.com/only", "https://u:secret@bad host/o/r"} {
		_, err := ParseRepo(remote)
		require.Error(t, err, remote)
		assert.NotContains(t, err.Error(), "secret")
	}
}
