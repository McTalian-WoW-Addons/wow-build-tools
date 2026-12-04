package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// depsConfig is the base branch's config; laxConfig is what a pull request
	// changes it to.
	depsConfig = "source: commits\nrules: {deps: patch}\ntypes: [deps]\n"
	laxConfig  = "source: commits\nrules: {wip: major}\ntypes: [wip]\n"

	depsAccepted = `{"squashValid":true,"titleType":"deps","titleReleaseType":"patch","rebaseValid":false,"valid":true,` +
		`"labels":["squash-valid","release:patch"]}`
	wipRejected = `{"squashValid":false,"titleType":"wip","titleReleaseType":"no-release","rebaseValid":false,"valid":false}`
)

// validateTitle runs validate-pr on a title alone, as for a squash merge.
func validateTitle(t *testing.T, title string, flags ...string) (string, error) {
	t.Helper()
	return runReleaseValidate(t, append(flags, "--", "x", "y", title, "true", "false")...)
}

func TestReleaseValidatePRConfigOverridesTheCheckout(t *testing.T) {
	checkout := releaseTestRepo(t)
	writeReleaseConfig(t, checkout, laxConfig)
	base := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(base, []byte(depsConfig), 0o600))

	t.Run("config file", func(t *testing.T) {
		out, err := validateTitle(t, "deps: bump", "--repo-root", checkout, "--config", base)
		require.NoError(t, err)
		assert.JSONEq(t, depsAccepted, out)
	})
	t.Run("the checkout's change does not count", func(t *testing.T) {
		out, err := validateTitle(t, "wip: anything", "--repo-root", checkout, "--config", base)
		require.Error(t, err)
		assert.JSONEq(t, wipRejected, out)
	})
	t.Run("default config", func(t *testing.T) {
		out, err := validateTitle(t, "wip: anything", "--repo-root", checkout, "--default-config")
		require.Error(t, err)
		assert.JSONEq(t, wipRejected, out)
	})
}

func TestReleaseValidatePRConfigErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.yaml")
	out, err := validateTitle(t, "fix: a", "--config", missing)
	require.Error(t, err)
	assert.Contains(t, out, "reading release config")
	assert.NotContains(t, out, `"valid"`)

	invalid := filepath.Join(t.TempDir(), "bad.yaml")
	require.NoError(t, os.WriteFile(invalid, []byte("surprise: 1\n"), 0o600))
	out, err = validateTitle(t, "fix: a", "--config", invalid)
	require.Error(t, err)
	assert.Contains(t, out, "field surprise not found")
}

// validateTitleKeepingStderr is validateTitle for usage errors, which cobra
// prints to standard error.
func validateTitleKeepingStderr(t *testing.T, title string, flags ...string) (string, error) {
	t.Helper()
	logger.InitLogger()
	var out, errOut bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errOut)
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
		releaseValidateCmd.SilenceUsage, releaseValidateCmd.SilenceErrors = false, false
		resetValidateFlags(t)
	})
	rootCmd.SetArgs(append(append([]string{"release", "validate-pr"}, flags...), "--", "x", "y", title))
	err := rootCmd.Execute()
	return out.String(), err
}

func TestReleaseValidatePRConfigFlagsExclude(t *testing.T) {
	_, err := validateTitleKeepingStderr(t, "fix: a", "--config", "a", "--default-config")
	assert.ErrorContains(t, err, "none of the others can be")
}

// The script that the release workflows use to pick the flags.
func TestReleaseBaseConfigScript(t *testing.T) {
	script, err := filepath.Abs(filepath.Join("..", ".github", "scripts", "release-base-config.sh"))
	require.NoError(t, err)
	tmp := t.TempDir()
	fakeBinary := func(name, help string) string {
		path := filepath.Join(tmp, name)
		require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\necho '"+help+"'\n"), 0o700))
		return path
	}
	current, old := fakeBinary("current", "--config --default-config"), fakeBinary("old", "--commits-file")

	repo := releaseTestRepo(t)
	writeReleaseConfig(t, repo, depsConfig)
	gitAdd := exec.Command("git", "-C", repo, "add", ".wbt-release.yaml")
	require.NoError(t, gitAdd.Run())
	commitIn(t, repo, "chore: config")
	// The checkout differs from every commit.
	writeReleaseConfig(t, repo, laxConfig)
	dest := filepath.Join(tmp, "base.yaml")

	run := func(bin, base string) (string, error) {
		out, err := exec.Command("bash", script, bin, repo, base, dest).Output()
		return strings.TrimSpace(string(out)), err
	}

	out, err := run(current, "HEAD")
	require.NoError(t, err)
	assert.Equal(t, "--config\n"+dest, out)
	data, err := os.ReadFile(dest)
	require.NoError(t, err)
	assert.Equal(t, depsConfig, string(data))

	out, err = run(current, "HEAD~1")
	require.NoError(t, err)
	assert.Equal(t, "--default-config", out)

	_, err = run(current, "0123456789012345678901234567890123456789")
	assert.Error(t, err)

	out, err = run(old, "HEAD")
	require.NoError(t, err)
	assert.Empty(t, out)
}
