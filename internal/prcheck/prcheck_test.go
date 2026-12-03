package prcheck

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
}

// repo makes a repository whose "pr" branch adds the given commits to "main".
func repo(t *testing.T, messages ...string) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "feat!: already released")
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	for _, m := range messages {
		gitIn(t, dir, "commit", "-q", "--allow-empty", "--allow-empty-message", "-m", m)
	}
	return dir
}

func validateJSON(t *testing.T, opts Options) string {
	t.Helper()
	result, err := Validate(opts)
	require.NoError(t, err)
	data, err := json.Marshal(result)
	require.NoError(t, err)
	return string(data)
}

func TestValidateOutput(t *testing.T) {
	dir := repo(t, "feat: thing", "fix: bug")
	invalid := repo(t, "feat: thing", "wip")
	empty := repo(t)
	tests := []struct {
		name           string
		dir, title     string
		squash, rebase bool
		want           string
	}{
		{"both valid and consistent", dir, "feat: thing", true, true,
			`{"squashValid":true,"titleType":"feat","titleReleaseType":"minor","rebaseValid":true,"commitReleaseType":"minor",` +
				`"valid":true,"consistent":true,"labels":["squash-valid","rebase-valid","release:minor"]}`},
		{"both valid but inconsistent", dir, "fix: thing", true, true,
			`{"squashValid":true,"titleType":"fix","titleReleaseType":"patch","rebaseValid":true,"commitReleaseType":"minor",` +
				`"valid":true,"consistent":false,"error":"PR title implies patch but commits imply minor"}`},
		{"invalid title", dir, "invalid title", true, true,
			`{"squashValid":false,"titleType":"invalid","titleReleaseType":"no-release","rebaseValid":true,"commitReleaseType":"minor",` +
				`"valid":true,"labels":["rebase-valid","release:minor"]}`},
		{"invalid commit", invalid, "docs: x", true, true,
			`{"squashValid":true,"titleType":"docs","titleReleaseType":"no-release","rebaseValid":false,"commitReleaseType":"minor",` +
				`"valid":true,"labels":["squash-valid","release:no-release"]}`},
		{"no commits", empty, "feat: x", true, true,
			`{"squashValid":true,"titleType":"feat","titleReleaseType":"minor","rebaseValid":true,"commitReleaseType":"no-release",` +
				`"valid":true,"consistent":false,"error":"PR title implies minor but commits imply no-release"}`},
		{"squash only", dir, "feat!: x", true, false,
			`{"squashValid":true,"titleType":"feat","titleReleaseType":"major","rebaseValid":false,"valid":true,` +
				`"labels":["squash-valid","release:major"]}`},
		{"rebase only", dir, "invalid", false, true,
			`{"squashValid":false,"rebaseValid":true,"commitReleaseType":"minor","valid":true,"labels":["rebase-valid","release:minor"]}`},
		{"nothing allowed", dir, "feat: x", false, false,
			`{"squashValid":false,"rebaseValid":false,"valid":false}`},
		{"empty title", dir, "", true, false,
			`{"squashValid":false,"titleType":"unknown","titleReleaseType":"no-release","rebaseValid":false,"valid":false}`},
		{"blank title", dir, "  ", true, false,
			`{"squashValid":false,"titleType":"unknown","titleReleaseType":"no-release","rebaseValid":false,"valid":false}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := validateJSON(t, Options{
				Base: "main", Head: "pr", Title: tt.title, RepoRoot: tt.dir,
				SquashAllowed: tt.squash, RebaseAllowed: tt.rebase,
			})
			assert.JSONEq(t, tt.want, got)
		})
	}
}

func TestValidateReadsFullMessages(t *testing.T) {
	dir := repo(t, "fix: a\n\nBREAKING CHANGE: b", "")
	result, err := Validate(Options{Base: "main", Head: "pr", RepoRoot: dir, RebaseAllowed: true})
	require.NoError(t, err)
	assert.True(t, result.RebaseValid)
	assert.Equal(t, "major", result.CommitReleaseType)
}

func TestValidateDefaultsToCurrentDirectory(t *testing.T) {
	t.Chdir(repo(t, "fix: a"))
	result, err := Validate(Options{Base: "main", Head: "pr", RebaseAllowed: true})
	require.NoError(t, err)
	assert.Equal(t, "patch", result.CommitReleaseType)
}

func commitsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "commits.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestValidateCommitsFile(t *testing.T) {
	path := commitsFile(t, `["locale: x", "chore: y\n\nbreaking change: z"]`)
	result, err := Validate(Options{Base: "unused", Head: "unused", CommitsFile: path, RebaseAllowed: true})
	require.NoError(t, err)
	assert.Equal(t, []string{"rebase-valid", "release:major"}, result.Labels)
}

func TestValidateErrors(t *testing.T) {
	dir := repo(t)
	tests := map[string]Options{
		"unknown ref":      {Base: "no-such-ref", Head: "pr", RepoRoot: dir},
		"option as ref":    {Base: "--all", Head: "pr", RepoRoot: dir},
		"missing file":     {CommitsFile: filepath.Join(dir, "missing.json")},
		"not a JSON array": {CommitsFile: commitsFile(t, `{"a":1}`)},
	}
	for name, opts := range tests {
		opts.RebaseAllowed = true
		_, err := Validate(opts)
		assert.Error(t, err, name)
	}
}
