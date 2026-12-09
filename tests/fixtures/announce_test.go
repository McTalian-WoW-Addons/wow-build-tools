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
	// Every expression of the script stands for a project ID or a name.
	script := regexp.MustCompile(`\$\{\{[^}]*\}\}`).ReplaceAllString(links.Run, "123")

	for tag, linked := range map[string]bool{
		"v1.2.3":         true,
		"v1.2.3-alpha.1": false,
		"v1.2.3-Beta":    false,
		"":               false,
	} {
		output := filepath.Join(t.TempDir(), "output")
		cmd := exec.Command("bash", "-eo", "pipefail", "-c", script)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "TAG_NAME=" + tag, "GITHUB_OUTPUT=" + output}
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))

		written, err := os.ReadFile(output)
		require.NoError(t, err)
		assert.Contains(t, string(written), "[CurseForge]", "tag %q", tag)
		assert.Contains(t, string(written), "[Wago]", "tag %q", tag)
		if linked {
			assert.Contains(t, string(written), "[WoWInterface]", "tag %q", tag)
		} else {
			assert.NotContains(t, string(written), "[WoWInterface]", "tag %q", tag)
		}
	}
}
