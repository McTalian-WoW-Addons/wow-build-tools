package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func remoteGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// cloneWithRemoteTags returns a clone tagged 1.0.0 whose origin then gets
// remoteTags, which the clone does not fetch.
func cloneWithRemoteTags(t *testing.T, remoteTags ...string) string {
	t.Helper()
	origin, clone := t.TempDir(), filepath.Join(t.TempDir(), "clone")
	remoteGit(t, origin, "init", "-q")
	remoteGit(t, origin, "commit", "-q", "--allow-empty", "-m", "init")
	remoteGit(t, origin, "tag", "1.0.0")
	remoteGit(t, origin, "clone", "-q", origin, clone)
	for _, tag := range remoteTags {
		remoteGit(t, origin, "tag", "-a", "-m", tag, tag)
	}
	return clone
}

func TestNewerOriginTag(t *testing.T) {
	for _, tc := range []struct {
		name string
		tags []string
		want string
	}{
		{"current", nil, ""},
		{"newer", []string{"v1.0.1", "1.10.0", "1.9.0"}, "1.10.0"},
		{"older", []string{"0.9.0"}, ""},
		{"same version, other spelling", []string{"v1.0.0"}, ""},
		{"prerelease and floating", []string{"v2", "v2.0", "2.0.0-beta.1", "nightly"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := NewerOriginTag(cloneWithRemoteTags(t, tc.tags...))
			if got != tc.want || ok != (tc.want != "") {
				t.Errorf("got %q, %v want %q", got, ok, tc.want)
			}
		})
	}
}

func TestNewerOriginTagSilent(t *testing.T) {
	t.Run("unreachable", func(t *testing.T) {
		dir := cloneWithRemoteTags(t, "2.0.0")
		remoteGit(t, dir, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone"))
		if got, ok := NewerOriginTag(dir); ok {
			t.Errorf("got %q", got)
		}
	})
	t.Run("no origin, despite a path of that name", func(t *testing.T) {
		dir := cloneWithRemoteTags(t, "2.0.0")
		remoteGit(t, dir, "remote", "remove", "origin")
		remoteGit(t, dir, "clone", "-q", dir, filepath.Join(dir, "origin"))
		remoteGit(t, filepath.Join(dir, "origin"), "tag", "3.0.0")
		if got, ok := NewerOriginTag(dir); ok {
			t.Errorf("got %q", got)
		}
	})
	t.Run("not a repository", func(t *testing.T) {
		if got, ok := NewerOriginTag(t.TempDir()); ok {
			t.Errorf("got %q", got)
		}
	})
	t.Run("no answer in time", func(t *testing.T) {
		dir := cloneWithRemoteTags(t, "2.0.0")
		remoteGit(t, dir, "remote", "set-url", "origin", "ssh://example.invalid/repo")
		t.Setenv("GIT_SSH_COMMAND", "sleep 30 #")
		defer func(d time.Duration) { remoteTimeout = d }(remoteTimeout)
		remoteTimeout = 200 * time.Millisecond
		start := time.Now()
		if got, ok := NewerOriginTag(dir); ok {
			t.Errorf("got %q", got)
		}
		if d := time.Since(start); d > 10*time.Second {
			t.Errorf("took %s", d)
		}
	})
}

func TestBatchSSH(t *testing.T) {
	dir := cloneWithRemoteTags(t)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_SSH_COMMAND", "")
	t.Setenv("GIT_SSH", "")
	check := func(want string) {
		t.Helper()
		if got := batchSSH(t.Context(), dir); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
	check("ssh -oBatchMode=yes")
	t.Setenv("GIT_SSH", "plink")
	check("")
	remoteGit(t, dir, "config", "core.sshCommand", "ssh -i key")
	check("ssh -i key -oBatchMode=yes")
	t.Setenv("GIT_SSH_COMMAND", "other")
	check("other -oBatchMode=yes")
}
