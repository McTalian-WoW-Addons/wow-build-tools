//go:build linux

package fixtures_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

// The announcement links WoWInterface only for the tags the build uploads there.
func TestAnnouncementLinksWowiForFullReleasesOnly(t *testing.T) {
	var parsed struct {
		Jobs map[string]struct {
			Steps []releaseStep `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(readRepoFile(t, ".github/workflows/package-and-distribute.yml")), &parsed))
	var links releaseStep
	for _, s := range parsed.Jobs["announce"].Steps {
		if s.ID == "distro-links" {
			links = s
		}
	}
	require.NotEmpty(t, links.Run)
	assert.Contains(t, links.Env["TAG_NAME"], "github.event.release.tag_name")
	assert.Contains(t, readRepoFile(t, ".github/workflows/package-and-distribute.yml"), "          fetch-tags: true\n", "the announce job reads the tags of its checkout")
	// Every expression of the script stands for a project ID or a name.
	script := regexp.MustCompile(`\$\{\{[^}]*\}\}`).ReplaceAllString(links.Run, "123")

	for name, c := range map[string]struct {
		eventTag string
		headTags []string
		linked   bool
	}{
		"release event":       {"v1.2.3", nil, true},
		"alpha event":         {"v1.2.3-alpha.1", nil, false},
		"beta event":          {"v1.2.3-Beta", nil, false},
		"tagged commit":       {"", []string{"v1.2.3"}, true},
		"tagged alpha commit": {"", []string{"v1.2.3-alpha.1"}, false},
		"two tags":            {"", []string{"v1.2.3", "v1.2.3-beta"}, false},
		"no tag":              {"", nil, false},
	} {
		tag, linked := c.eventTag, c.linked
		repo := t.TempDir()
		git := func(args ...string) {
			cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=test",
				"-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
		}
		git("init", "-q", "-b", "main")
		git("commit", "-q", "--allow-empty", "-m", "feat: one")
		for _, headTag := range c.headTags {
			git("tag", headTag)
		}
		output := filepath.Join(t.TempDir(), "output")
		cmd := exec.Command("bash", "-eo", "pipefail", "-c", script)
		cmd.Dir = repo
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "TAG_NAME=" + tag, "GITHUB_OUTPUT=" + output}
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))

		written, err := os.ReadFile(output)
		require.NoError(t, err)
		assert.Contains(t, string(written), "[CurseForge]", name)
		assert.Contains(t, string(written), "[Wago]", name)
		if linked {
			assert.Contains(t, string(written), "[WoWInterface]", name)
		} else {
			assert.NotContains(t, string(written), "[WoWInterface]", name)
		}
	}
}
