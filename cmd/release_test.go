package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/cmdargs"
	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func releaseTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"remote", "add", "origin", "git@github.com:o/r.git"},
		{"commit", "-q", "--allow-empty", "-m", "chore: start"},
		{"tag", "v1.0.0"},
		{"commit", "-q", "--allow-empty", "-m", "feat: shiny"},
	} {
		c := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := c.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	return dir
}

func runRelease(t *testing.T, args ...string) (stdout, stderr string) {
	t.Helper()
	logger.InitLogger()
	var out, errOut bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errOut)
	noSplash := cmdargs.RootParams.NoSplash
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		cmdargs.RootParams.NoSplash = noSplash
		releaseNextParams = releaseRangeParams{Dir: ".", To: "HEAD"}
		releaseNotesParams.releaseRangeParams = releaseRangeParams{Dir: ".", To: "HEAD"}
		releaseNotesParams.RepoURL, releaseNotesParams.Date = "", ""
	})
	rootCmd.SetArgs(append([]string{"release"}, args...))
	require.NoError(t, rootCmd.Execute())
	return out.String(), errOut.String()
}

func TestReleaseNextWritesActionsOutputs(t *testing.T) {
	dir := releaseTestRepo(t)
	output := filepath.Join(t.TempDir(), "output")
	t.Setenv("GITHUB_OUTPUT", output)

	stdout, _ := runRelease(t, "next", "--dir", dir)

	assert.Contains(t, stdout, "next version: 1.1.0 (minor bump from v1.0.0)")
	assert.Contains(t, stdout, "feat: shiny")
	got, err := os.ReadFile(output)
	require.NoError(t, err)
	assert.Equal(t, "version=1.1.0\nbump=minor\nreleased=true\n", string(got))
}

func TestReleaseNextWithoutRelease(t *testing.T) {
	dir := releaseTestRepo(t)
	output := filepath.Join(t.TempDir(), "output")
	t.Setenv("GITHUB_OUTPUT", output)

	stdout, _ := runRelease(t, "next", "--dir", dir, "--to", "v1.0.0")

	assert.Contains(t, stdout, "no release")
	got, err := os.ReadFile(output)
	require.NoError(t, err)
	assert.Equal(t, "version=\nbump=\nreleased=false\n", string(got))
}

func TestReleaseNotes(t *testing.T) {
	dir := releaseTestRepo(t)

	stdout, _ := runRelease(t, "notes", "--dir", dir, "--date", "2026-01-02")

	assert.Contains(t, stdout, "## [1.1.0](https://github.com/o/r/compare/v1.0.0...v1.1.0) (2026-01-02)\n\n### ✨ Features\n\n* shiny ([")
}

func TestReleaseNotesWithoutReleaseLeavesStdoutEmpty(t *testing.T) {
	dir := releaseTestRepo(t)

	stdout, stderr := runRelease(t, "notes", "--dir", dir, "--to", "v1.0.0")

	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "no release")
}
