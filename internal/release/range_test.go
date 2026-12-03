package release

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testGit struct {
	t   *testing.T
	dir string
}

func newTestGit(t *testing.T) testGit {
	g := testGit{t: t, dir: t.TempDir()}
	g.run("init", "-q", "-b", "main")
	return g
}

func (g testGit) run(args ...string) string {
	g.t.Helper()
	c := exec.Command("git", append([]string{"-C", g.dir, "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_COMMITTER_DATE=2026-03-04T23:30:00-05:00")
	out, err := c.CombinedOutput()
	require.NoError(g.t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

func (g testGit) commit(msg string) string {
	g.t.Helper()
	g.run("commit", "-q", "--allow-empty", "-m", msg)
	return g.run("rev-parse", "HEAD")
}

func TestPlanRange(t *testing.T) {
	g := newTestGit(t)
	g.commit("feat: first")
	g.run("tag", "v1.2.0")
	fix := g.commit("fix: one")
	g.run("tag", "v1.2.1")
	g.commit("feat: two")
	g.commit("chore: three")
	// Neither a moving major tag nor a pre-release marks a release.
	g.run("tag", "v1")
	g.run("tag", "v9.0.0-beta.1")
	// A tag the range's end does not contain is not its previous release.
	g.run("checkout", "-q", "-b", "other", "v1.2.1")
	g.commit("fix: elsewhere")
	g.run("tag", "v3.0.0")
	g.run("checkout", "-q", "main")

	cases := []struct {
		name, from, to           string
		wantPrevious, wantNext   string
		wantCommits, wantTrigger int
	}{
		{"pending", "", "", "v1.2.1", "1.3.0", 2, 1},
		{"replay", "v1.2.0", "v1.2.1", "v1.2.0", "1.2.1", 1, 1},
		{"from a commit", fix, "HEAD", "v1.2.1", "1.3.0", 2, 1},
		{"at the latest tag", "", "v1.2.1", "v1.2.1", "", 0, 0},
	}
	for _, c := range cases {
		p, err := PlanRange(DefaultConfig(), g.dir, c.from, c.to)
		require.NoError(t, err, c.name)
		assert.Equal(t, c.wantPrevious, p.PreviousTag, c.name)
		assert.Equal(t, c.wantNext, p.Next, c.name)
		assert.Equal(t, c.wantCommits, p.CommitCount(), c.name)
		assert.Len(t, p.Triggers, c.wantTrigger, c.name)
	}

	for _, bad := range [][2]string{{"nope", "HEAD"}, {"", "nope"}, {"--all", "HEAD"}} {
		_, err := PlanRange(DefaultConfig(), g.dir, bad[0], bad[1])
		assert.Error(t, err, bad)
	}
}

func TestPlanRangeFirstRelease(t *testing.T) {
	g := newTestGit(t)
	g.commit("chore: start")
	g.commit("fix: it")

	p, err := PlanRange(DefaultConfig(), g.dir, "", "")

	require.NoError(t, err)
	assert.Equal(t, "1.0.0", p.Next)
	assert.Empty(t, p.PreviousTag)
	assert.Equal(t, 2, p.CommitCount())
}

func TestPlanRangeRejectsShallowCloneWithoutTags(t *testing.T) {
	g := newTestGit(t)
	g.commit("fix: old")
	g.commit("fix: new")
	clone := t.TempDir()
	out, err := exec.Command("git", "clone", "-q", "--depth", "1", "file://"+g.dir, clone).CombinedOutput()
	require.NoError(t, err, string(out))

	_, err = PlanRange(DefaultConfig(), clone, "", "")

	assert.ErrorContains(t, err, "shallow")
}

func TestPlanRangeDropsRevertedCommits(t *testing.T) {
	g := newTestGit(t)
	g.commit("chore: start")
	g.run("tag", "v1.0.0")
	feat := g.commit("feat: undone")
	g.commit("revert: feat: undone\n\nThis reverts commit " + feat + ".")

	p, err := PlanRange(DefaultConfig(), g.dir, "", "")

	require.NoError(t, err)
	assert.Empty(t, p.Next)
	assert.Empty(t, p.Entries)
}

func TestPlanRangeKeepsRevertOfAnEarlierRelease(t *testing.T) {
	g := newTestGit(t)
	feat := g.commit("feat: shipped")
	g.run("tag", "v1.0.0")
	g.commit("revert: feat: shipped\n\nThis reverts commit " + feat + ".")

	p, err := PlanRange(DefaultConfig(), g.dir, "", "")

	require.NoError(t, err)
	assert.Equal(t, "1.0.1", p.Next)
}

func TestCommitDateIsUTC(t *testing.T) {
	g := newTestGit(t)
	g.commit("fix: late")

	date, err := CommitDate(g.dir, "HEAD")

	require.NoError(t, err)
	assert.Equal(t, "2026-03-05", date)
}
