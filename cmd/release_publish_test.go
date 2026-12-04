package cmd

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReleasePublishDryRun(t *testing.T) {
	dir := releaseTestRepo(t)
	origin := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "--bare", origin},
		{"-C", dir, "branch", "-M", "main"},
		{"-C", dir, "remote", "set-url", "origin", origin},
		{"-C", dir, "push", "-q", "--no-verify", "origin", "main", "v1.0.0"},
	} {
		out, err := exec.Command("git", args...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/repos/o/r/releases" {
			_, _ = w.Write([]byte("[]"))
			return
		}
		if r.URL.Path == "/repos/o/r/releases/tags/v1.0.0" {
			_, _ = w.Write([]byte(`{"tag_name":"v1.0.0"}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/pulls") {
			_, _ = w.Write([]byte("[]"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	t.Setenv("GITHUB_API_URL", server.URL)
	t.Setenv("GITHUB_TOKEN", "tok")
	t.Cleanup(func() { releasePublishParams = releasePublishArgs{Dir: "."} })

	stdout, _ := runRelease(t, "publish", "--dry-run", "--dir", dir, "--repo-url", "https://github.com/o/r")

	assert.Contains(t, stdout, "releasing 1.1.0")
	assert.Contains(t, stdout, "would create the GitHub release")
	head, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	require.NoError(t, err)
	assert.Equal(t, []string{
		"GET /repos/o/r/releases/tags/v1.0.0", "GET /repos/o/r/releases/tags/v1.1.0", "GET /repos/o/r/releases",
		"GET /repos/o/r/commits/" + strings.TrimSpace(string(head)) + "/pulls",
	}, asked)
	assert.Contains(t, stdout, "no released pull requests or issues to update")
}
