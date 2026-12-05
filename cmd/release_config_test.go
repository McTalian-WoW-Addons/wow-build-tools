package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/McTalian/wow-build-tools/internal/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// docsConfig releases "docs" as major and nothing else, unlike the default.
const docsConfig = "source: commits\nrules: {docs: major}\nsections: [{type: docs, heading: Words}]\ntypes: [docs]\n"

func writeReleaseConfig(t *testing.T, dir, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, release.ConfigFileName), []byte(content), 0o600))
}

func commitIn(t *testing.T, dir, message string) {
	t.Helper()
	c := exec.Command("git", "-C", dir, "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", message)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := c.CombinedOutput()
	require.NoError(t, err, string(out))
}

func TestReleaseNextAndNotesFollowTheRepositoryConfig(t *testing.T) {
	dir := releaseTestRepo(t)
	commitIn(t, dir, "docs: manual")
	writeReleaseConfig(t, dir, docsConfig)

	next, _ := runRelease(t, "next", "--dir", dir)
	notes, _ := runRelease(t, "notes", "--dir", dir, "--date", "2026-01-02")

	assert.Contains(t, next, "next version: 2.0.0 (major bump from v1.0.0)")
	assert.Contains(t, notes, "### Words\n\n* manual")
	assert.NotContains(t, notes, "shiny")
}

func runLocaleAuto(t *testing.T, dir string) (string, error) {
	t.Helper()
	logger.InitLogger()
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&bytes.Buffer{})
	saved := localeResolveParams
	defer func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		localeResolveParams = saved
		resetCommands()
	}()
	rootCmd.SetArgs([]string{"locale", "resolve", "--no-splash", "--bump", "auto", "--dir", dir, "--base", "v1.0.0"})
	err := rootCmd.Execute()
	return out.String(), err
}

func TestLocaleResolveAutoFollowsTheRepositoryConfig(t *testing.T) {
	dir := releaseTestRepo(t)
	commitIn(t, dir, "docs: manual")
	locales := filepath.Join(dir, "locale")
	require.NoError(t, os.Mkdir(locales, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(locales, "enUS.lua"), []byte("-- none\n"), 0o600))

	out, err := runLocaleAuto(t, locales)
	require.NoError(t, err)
	assert.Contains(t, out, "bump auto: minor")

	writeReleaseConfig(t, dir, docsConfig)
	out, err = runLocaleAuto(t, locales)
	require.NoError(t, err)
	assert.Contains(t, out, "bump auto: major")

	writeReleaseConfig(t, dir, "nope: 1\n")
	_, err = runLocaleAuto(t, locales)
	assert.ErrorContains(t, err, "field nope not found")
}

func TestReleaseMigrateWritesTheRepositoryConfig(t *testing.T) {
	dir := releaseTestRepo(t)
	data, err := os.ReadFile(filepath.Join("..", "internal", "release", "testdata", "shared.releaserc.json"))
	require.NoError(t, err)
	sub := filepath.Join(dir, "tools")
	require.NoError(t, os.Mkdir(sub, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(sub, ".releaserc.json"), data, 0o600))
	// The repository top, as git and so the loader name it.
	top, ok, err := release.RepoTop(dir)
	require.NoError(t, err)
	require.True(t, ok)
	dest := filepath.Join(top, release.ConfigFileName)

	out, err := runReleaseMigrate(t, "--dir", sub)

	require.NoError(t, err)
	assert.Contains(t, out, "wrote "+dest)
	assert.Contains(t, out, "- branches[0]:")
	cfg, err := release.LoadConfig(dir)
	require.NoError(t, err)
	assert.Equal(t, release.DefaultConfig(), cfg)

	require.NoError(t, os.WriteFile(dest, []byte("mine"), 0o600))
	_, err = runReleaseMigrate(t, "--dir", sub)
	assert.ErrorContains(t, err, "creating output file")
	kept, err := os.ReadFile(dest)
	require.NoError(t, err)
	assert.Equal(t, "mine", string(kept))
}

func TestReleaseMigrateOutsideARepository(t *testing.T) {
	_, err := runReleaseMigrate(t, "--dir", t.TempDir(), "--config", filepath.Join("..", "internal", "release", "testdata", "shared.releaserc.json"))
	assert.ErrorContains(t, err, "pass --output")
}
