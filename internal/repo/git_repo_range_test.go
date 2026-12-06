package repo

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gitAt runs git with the author and committer dates set to date.
func (f *tagFixture) gitAt(date string, args ...string) {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = f.dir
	cmd.Env = append(cmd.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	out, err := cmd.CombinedOutput()
	require.NoError(f.t, err, "git %v: %s", args, out)
}

func (f *tagFixture) commitOn(date, message string) {
	f.t.Helper()
	f.gitAt(date, "commit", "-q", "--allow-empty", "-m", message)
}

func (f *tagFixture) mergeOn(date, branch string) {
	f.t.Helper()
	f.gitAt(date, "merge", "-q", "--no-ff", "-m", "merge "+branch, branch)
}

func (f *tagFixture) defaultBranch() string {
	f.t.Helper()
	cmd := exec.Command("git", "branch", "--show-current")
	cmd.Dir = f.dir
	out, err := cmd.Output()
	require.NoError(f.t, err)
	return strings.TrimSpace(string(out))
}

// A branch forked before the previous release and merged after it adds commits
// to previous..HEAD even when their dates are older than the release.
func TestGitRepo_Changelog_MergedBranchWithOlderDates(t *testing.T) {
	for _, kind := range tagKinds {
		t.Run(kind.name, func(t *testing.T) {
			f := newTagFixture(t)
			f.commitOn("2020-01-01T00:00:00Z", "base")
			main := f.defaultBranch()
			f.git("switch", "-q", "-c", "side")
			f.commitOn("2020-01-02T00:00:00Z", "side work")
			f.git("switch", "-q", main)
			f.commitOn("2020-02-01T00:00:00Z", "main work")
			kind.tag(f, "v1.0.0")
			f.mergeOn("2020-03-01T00:00:00Z", "side")
			kind.tag(f, "v1.0.1")

			got := f.resolve()

			assert.Equal(t, "v1.0.0", got.previous)
			assertCommits(t, got.changelog, []string{"side work", "merge side"}, []string{"base", "main work"})
		})
	}
}

// A commit reachable from the previous release is not in previous..HEAD, even
// when it is newer than the release and another path reaches it first.
func TestGitRepo_Changelog_ReachableFromPreviousIsExcluded(t *testing.T) {
	for _, kind := range tagKinds {
		t.Run(kind.name, func(t *testing.T) {
			f := newTagFixture(t)
			f.commitOn("2020-01-01T00:00:00Z", "base")
			main := f.defaultBranch()
			f.git("switch", "-q", "-c", "side")
			f.commitOn("2020-06-01T00:00:00Z", "skewed side")
			f.git("switch", "-q", main)
			f.commitOn("2020-02-01T00:00:00Z", "main work")
			f.mergeOn("2020-03-01T00:00:00Z", "side")
			kind.tag(f, "v1.0.0")
			f.git("switch", "-q", "side")
			f.commitOn("2020-07-01T00:00:00Z", "after release")
			f.git("switch", "-q", main)
			f.mergeOn("2020-08-01T00:00:00Z", "side")
			kind.tag(f, "v1.0.1")

			got := f.resolve()

			assert.Equal(t, "v1.0.0", got.previous)
			assertCommits(t, got.changelog, []string{"after release", "merge side"}, []string{"base", "main work", "skewed side"})
		})
	}
}

// Without a previous version the changelog lists every commit reachable from HEAD.
func TestGitRepo_Changelog_NoPreviousVersion(t *testing.T) {
	f := newTagFixture(t)
	f.commitOn("2020-01-01T00:00:00Z", "base")
	main := f.defaultBranch()
	f.git("switch", "-q", "-c", "side")
	f.commitOn("2020-01-02T00:00:00Z", "side work")
	f.git("switch", "-q", main)
	f.commitOn("2020-02-01T00:00:00Z", "main work")
	f.mergeOn("2020-03-01T00:00:00Z", "side")
	f.lightweight("v1.0.0")

	got := f.resolve()

	assert.Empty(t, got.previous)
	assertCommits(t, got.changelog, []string{"base", "side work", "main work", "merge side"}, nil)
}
