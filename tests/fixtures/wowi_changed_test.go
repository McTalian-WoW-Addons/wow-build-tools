//go:build linux

package fixtures_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type gitDir struct{ path string }

func (g gitDir) git(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = g.path
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + g.path, "GIT_CONFIG_NOSYSTEM=1"}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func (g gitDir) commit(t *testing.T, path, contents string) string {
	t.Helper()
	full := filepath.Join(g.path, path)
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(t, os.WriteFile(full, []byte(contents), 0o644))
	g.git(t, "add", "-A")
	g.git(t, "commit", "-m", "change "+path)
	return g.git(t, "rev-parse", "HEAD")
}

func newGitDir(t *testing.T) (gitDir, string) {
	t.Helper()
	g := gitDir{t.TempDir()}
	g.git(t, "init", "-q")
	return g, g.commit(t, "internal/upload/wowi.go", "package upload\n\nconst a = 1\n")
}

// decide returns what wowi-changed.sh writes to GITHUB_OUTPUT.
func (g gitDir) decide(t *testing.T, event, before string) (string, error) {
	t.Helper()
	script, err := filepath.Abs("wowi-changed.sh")
	require.NoError(t, err)
	output := filepath.Join(t.TempDir(), "output")
	require.NoError(t, os.WriteFile(output, nil, 0o644))

	cmd := exec.Command("bash", script)
	cmd.Dir = g.path
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + g.path, "GIT_CONFIG_NOSYSTEM=1",
		"GITHUB_EVENT_NAME=" + event, "BEFORE_SHA=" + before,
		"GITHUB_SHA=" + g.git(t, "rev-parse", "HEAD"), "GITHUB_OUTPUT=" + output,
	}
	log, runErr := cmd.CombinedOutput()
	t.Log(string(log))
	written, err := os.ReadFile(output)
	require.NoError(t, err)
	return strings.TrimSpace(string(written)), runErr
}

func TestWowiChangedOnPush(t *testing.T) {
	cases := map[string]struct {
		commits []string
		want    string
	}{
		"unrelated files":       {[]string{"README.md", "internal/upload/curse.go"}, "upload=false"},
		"upload tests only":     {[]string{"internal/upload/wowi_contract_test.go", "internal/httpclient/x_test.go"}, "upload=false"},
		"uploader":              {[]string{"internal/upload/wowi.go"}, "upload=true"},
		"shared upload code":    {[]string{"internal/upload/upload.go"}, "upload=true"},
		"http client":           {[]string{"internal/httpclient/httpclient.go"}, "upload=true"},
		"command":               {[]string{"cmd/upload_wowi.go"}, "upload=true"},
		"below later commits":   {[]string{"internal/upload/wowi.go", "README.md", "docs.md"}, "upload=true"},
		"between other commits": {[]string{"README.md", "cmd/upload.go", "docs.md"}, "upload=true"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			g, before := newGitDir(t)
			for _, path := range c.commits {
				g.commit(t, path, "changed\n")
			}
			got, err := g.decide(t, "push", before)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
}

func TestWowiChangedWhenTheUploaderMovesAway(t *testing.T) {
	g, before := newGitDir(t)
	g.git(t, "mv", "internal/upload/wowi.go", "internal/upload/interface.go")
	g.git(t, "commit", "-m", "move")

	got, err := g.decide(t, "push", before)
	require.NoError(t, err)
	assert.Equal(t, "upload=true", got)
}

func TestWowiChangedOnManualRun(t *testing.T) {
	g, _ := newGitDir(t)

	got, err := g.decide(t, "workflow_dispatch", "")
	require.NoError(t, err)
	assert.Equal(t, "upload=true", got)
}

func TestWowiChangedFailsWhenItCannotTell(t *testing.T) {
	g, first := newGitDir(t)
	g.git(t, "checkout", "-q", "-b", "side")
	side := g.commit(t, "side.md", "side\n")
	g.git(t, "checkout", "-q", "--detach", first)

	for _, before := range []string{"", strings.Repeat("0", 40), strings.Repeat("a", 40), side} {
		got, err := g.decide(t, "push", before)
		assert.Error(t, err, before)
		assert.Empty(t, got, before)
	}
	_, err := g.decide(t, "pull_request", first)
	assert.Error(t, err)
}

// A renamed or removed file would silently stop counting as upload code.
func TestWowiChangedWatchesFilesThatExist(t *testing.T) {
	script := readRepoFile(t, "tests/fixtures/wowi-changed.sh")
	for _, path := range []string{"cmd/upload.go", "cmd/upload_wowi.go", "internal/httpclient", "internal/upload/upload.go", "internal/upload/wowi.go"} {
		assert.Contains(t, script, "'"+path+"'")
		_, err := os.Stat(filepath.Join(repoRoot, path))
		assert.NoError(t, err)
	}
}
