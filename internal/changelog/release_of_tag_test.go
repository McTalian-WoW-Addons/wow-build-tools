package changelog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/github"
	"github.com/McTalian/wow-build-tools/internal/repo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// draftOnly has a release that only the list of releases shows, as a draft does.
type draftOnly struct{ github.Client }

func (draftOnly) GetRelease(string, string) (*github.GitHubRelease, error) {
	return nil, github.ErrReleaseNotFound
}

func (draftOnly) FindRelease(string, string) (*github.GitHubRelease, error) {
	return &github.GitHubRelease{Id: 7}, nil
}

func TestReleaseOfTag(t *testing.T) {
	for config, found := range map[string]bool{
		"source: commits\nrules: {}\ngithub: {draft: true}\n": true,
		"source: commits\nrules: {}\ngithub: {}\n":            false,
	} {
		dir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".wbt-release.yaml"), []byte(config), 0o644))
		vcs := &repo.MockVcsRepo{GetRepoRootFunc: func() string { return dir }}

		release, err := releaseOfTag(vcs, draftOnly{}, "o/r", "v1.0.0")

		if found {
			require.NoError(t, err)
			assert.Equal(t, 7, release.Id)
		} else {
			assert.ErrorIs(t, err, github.ErrReleaseNotFound)
		}
	}
}
