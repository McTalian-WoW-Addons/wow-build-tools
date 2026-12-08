//go:build linux

package fixtures_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

const draftOnly = "steps.publish.outputs.draft-tag != ''"

type releaseStep struct {
	Name string            `yaml:"name"`
	ID   string            `yaml:"id"`
	If   string            `yaml:"if"`
	Run  string            `yaml:"run"`
	Env  map[string]string `yaml:"env"`
}

// releaseSteps returns the steps of ci.yml's release job and the job's text.
func releaseSteps(t *testing.T) ([]releaseStep, string) {
	t.Helper()
	text := readRepoFile(t, ".github/workflows/ci.yml")
	var parsed struct {
		Jobs map[string]struct {
			Steps []releaseStep `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(text), &parsed))
	_, job, found := strings.Cut(text, "\n  release:\n")
	require.True(t, found)
	return parsed.Jobs["release"].Steps, code(job)
}

// The steps after publish run only for a draft, and the release job has no
// token that could upload to a distro.
func TestDraftReleaseSteps(t *testing.T) {
	steps, job := releaseSteps(t)
	publish := -1
	for i, s := range steps {
		if s.ID == "publish" {
			publish = i
		}
	}
	require.NotEqual(t, -1, publish)

	var names []string
	for _, s := range steps[publish+1:] {
		names = append(names, s.Name)
		assert.Equal(t, draftOnly, s.If, s.Name)
	}
	assert.Equal(t, []string{"Check out the drafted tag", "Package and attach to the draft", "Publish the draft release"}, names)

	for _, d := range distros {
		assert.NotContains(t, job, d.tokenVar)
	}
	assert.NotContains(t, job, "WOWI_API_TOKEN")
	assert.NotContains(t, job, "inherit")
}

func TestCheckOutTheDraftedTag(t *testing.T) {
	steps, _ := releaseSteps(t)
	var script string
	for _, s := range steps {
		if s.Name == "Check out the drafted tag" {
			script = s.Run
		}
	}
	require.NotEmpty(t, script)

	dir, origin := t.TempDir(), t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=test",
			"-c", "user.email=test@example.invalid", "-c", "core.hooksPath=/dev/null",
			"-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}
	require.NoError(t, exec.Command("git", "init", "-q", "--bare", origin).Run())
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "feat: one")
	tagged := git("rev-parse", "HEAD")
	git("tag", "v1.1.0")
	git("tag", "v1.1.0-alpha1")
	git("commit", "-q", "--allow-empty", "-m", "chore: later")
	git("remote", "add", "origin", origin)
	git("push", "-q", "origin", "main", "--tags")

	cmd := exec.Command("bash", "-e", "-o", "pipefail", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TAG=v1.1.0", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	assert.Equal(t, tagged, git("rev-parse", "HEAD"))
	assert.Equal(t, "v1.1.0", git("tag", "--points-at", "HEAD"))
}
