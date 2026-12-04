package prcheck

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeConfig(t *testing.T, dir, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, release.ConfigFileName), []byte(content), 0o600))
}

func TestValidateFollowsTheRepositoryConfig(t *testing.T) {
	dir := repo(t, "deps: bump", "locale: add")
	opts := Options{Base: "main", Head: "pr", Title: "deps: bump", SquashAllowed: true, RebaseAllowed: true, RepoRoot: dir}

	// Without a file: the shared types and rules.
	assert.JSONEq(t, `{"squashValid":false,"titleType":"deps","titleReleaseType":"no-release","rebaseValid":false,`+
		`"commitReleaseType":"patch","valid":false}`, validateJSON(t, opts))

	writeConfig(t, dir, "source: commits\nrules: {deps: minor}\ntypes: [deps, locale]\n")
	assert.JSONEq(t, `{"squashValid":true,"titleType":"deps","titleReleaseType":"minor","rebaseValid":true,`+
		`"commitReleaseType":"minor","valid":true,"consistent":true,`+
		`"labels":["squash-valid","rebase-valid","release:minor"]}`, validateJSON(t, opts))

	// A type left out of the list is rejected.
	opts.Title, opts.RebaseAllowed = "feat: thing", false
	assert.JSONEq(t, `{"squashValid":false,"titleType":"feat","titleReleaseType":"no-release","rebaseValid":false,"valid":false}`,
		validateJSON(t, opts))
}

// --commits-file needs no history, but the config of --repo-root still applies.
func TestValidateRejectsAnInvalidConfig(t *testing.T) {
	dir := repo(t)
	writeConfig(t, dir, "surprise: true\n")
	commits := filepath.Join(t.TempDir(), "commits.json")
	require.NoError(t, os.WriteFile(commits, []byte(`["fix: a"]`), 0o600))

	_, err := Validate(Options{Title: "fix: a", SquashAllowed: true, RebaseAllowed: true, RepoRoot: dir, CommitsFile: commits})

	assert.ErrorContains(t, err, "field surprise not found")
}
