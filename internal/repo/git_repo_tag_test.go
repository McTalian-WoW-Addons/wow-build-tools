package repo

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/McTalian/wow-build-tools/internal/tokens"
)

type tagFixture struct {
	t   *testing.T
	dir string
}

func newTagFixture(t *testing.T) *tagFixture {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	t.Setenv("GITHUB_REF", "")
	t.Setenv("GITHUB_REF_NAME", "")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)

	f := &tagFixture{t: t, dir: t.TempDir()}
	f.git("init", "-q")
	f.git("config", "user.email", "test@example.com")
	f.git("config", "user.name", "Test")
	f.git("remote", "add", "origin", "https://github.com/owner/repo.git")
	return f
}

func (f *tagFixture) git(args ...string) {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = f.dir
	out, err := cmd.CombinedOutput()
	require.NoError(f.t, err, "git %v: %s", args, out)
}

func (f *tagFixture) commit(message string) {
	f.t.Helper()
	f.git("commit", "-q", "--allow-empty", "-m", message)
}

func (f *tagFixture) lightweight(names ...string) {
	f.t.Helper()
	for _, name := range names {
		f.git("tag", name)
	}
}

func (f *tagFixture) annotated(names ...string) {
	f.t.Helper()
	for _, name := range names {
		f.git("tag", "-a", name, "-m", name)
	}
}

type tagResult struct {
	version   string
	current   string
	previous  string
	changelog string
}

func (f *tagFixture) resolve() tagResult {
	f.t.Helper()
	gR, err := NewGitRepo(&Repo{repoRoot: f.dir})
	require.NoError(f.t, err)
	stm := tokens.SimpleTokenMap{}
	require.NoError(f.t, gR.GetInjectionValues(&stm))
	changelog, err := gR.GetChangelog("Title")
	require.NoError(f.t, err)
	return tagResult{
		version:   stm[tokens.ProjectVersion],
		current:   gR.GetCurrentTag(),
		previous:  gR.GetPreviousVersion(),
		changelog: changelog,
	}
}

func assertCommits(t *testing.T, changelog string, included, excluded []string) {
	t.Helper()
	for _, message := range included {
		assert.Contains(t, changelog, "- "+message)
	}
	for _, message := range excluded {
		assert.NotContains(t, changelog, "- "+message)
	}
}

var tagKinds = []struct {
	name string
	tag  func(f *tagFixture, names ...string)
}{
	{name: "lightweight", tag: (*tagFixture).lightweight},
	{name: "annotated", tag: (*tagFixture).annotated},
}

func TestGitRepo_TagKinds_TagOnHead(t *testing.T) {
	for _, kind := range tagKinds {
		t.Run(kind.name, func(t *testing.T) {
			f := newTagFixture(t)
			f.commit("first")
			kind.tag(f, "v1.0.0")
			f.commit("second")
			kind.tag(f, "v1.0.1")

			got := f.resolve()

			assert.Equal(t, "v1.0.1", got.version)
			assert.Equal(t, "v1.0.1", got.current)
			assert.Equal(t, "v1.0.0", got.previous)
			assertCommits(t, got.changelog, []string{"second"}, []string{"first"})
		})
	}
}

func TestGitRepo_TagKinds_HeadAfterTag(t *testing.T) {
	for _, kind := range tagKinds {
		t.Run(kind.name, func(t *testing.T) {
			f := newTagFixture(t)
			f.commit("first")
			f.commit("second")
			kind.tag(f, "v1.0.0")
			f.commit("third")

			got := f.resolve()

			assert.Regexp(t, `^v1\.0\.0-1-g[0-9a-f]{7}$`, got.version)
			assert.Empty(t, got.current)
			assert.Equal(t, "v1.0.0", got.previous)
			assertCommits(t, got.changelog, []string{"third"}, []string{"first", "second"})
		})
	}
}

func TestGitRepo_TagKinds_TagFromEnvironment(t *testing.T) {
	for _, kind := range tagKinds {
		t.Run(kind.name, func(t *testing.T) {
			f := newTagFixture(t)
			f.commit("first")
			kind.tag(f, "v1.0.0")
			f.commit("second")
			kind.tag(f, "v1.0.1")
			t.Setenv("GITHUB_REF", "refs/tags/v1.0.1")
			t.Setenv("GITHUB_REF_NAME", "v1.0.1")

			got := f.resolve()

			assert.Equal(t, "v1.0.1", got.version)
			assert.Equal(t, "v1.0.0", got.previous)
			assertCommits(t, got.changelog, []string{"second"}, []string{"first"})
		})
	}
}

func TestGitRepo_TagKinds_TagOfTag(t *testing.T) {
	f := newTagFixture(t)
	f.commit("first")
	f.annotated("v0.9.0")
	f.git("tag", "-a", "v1.0.0", "-m", "nested", "v0.9.0")
	f.git("tag", "-d", "v0.9.0")

	got := f.resolve()

	assert.Equal(t, "v1.0.0", got.version)
}

func TestGitRepo_TagKinds_SeveralTagsOnHead(t *testing.T) {
	f := newTagFixture(t)
	f.commit("first")
	f.annotated("v1.0.0", "v1.0.1")

	got := f.resolve()

	assert.Equal(t, got.version, got.current)
	assert.Contains(t, []string{"v1.0.0", "v1.0.1"}, got.version)
}

func TestSortTagNameHashes_MovingMajor(t *testing.T) {
	expected := []string{"v3.0.0", "v2.1.0", "v2.0.1", "v2.0.0", "v2", "v1.9.0", "v1"}
	inputs := [][]string{
		{"v1", "v1.9.0", "v2", "v2.0.0", "v2.0.1", "v2.1.0", "v3.0.0"},
		{"v2", "v3.0.0", "v2.0.0", "v1", "v2.1.0", "v1.9.0", "v2.0.1"},
		{"v2.0.0", "v2", "v2.1.0", "v1.9.0", "v3.0.0", "v2.0.1", "v1"},
	}

	for _, input := range inputs {
		tags := make([]tagNameHash, len(input))
		for i, name := range input {
			tags[i] = tagNameHash{Name: name}
		}

		sortTagNameHashes(tags)

		result := make([]string, len(tags))
		for i, tag := range tags {
			result[i] = tag.Name
		}
		assert.Equal(t, expected, result, "input %v", input)
	}
}

// movingMajorHistory builds v1.9.0, then v2.0.0, then v2.1.0 with the moving
// v2 tag beside it, one commit each.
func movingMajorHistory(t *testing.T, tag func(f *tagFixture, names ...string)) *tagFixture {
	t.Helper()
	f := newTagFixture(t)
	f.commit("first")
	tag(f, "v1.9.0")
	f.commit("second")
	tag(f, "v2.0.0")
	f.commit("third")
	tag(f, "v2", "v2.1.0")
	return f
}

func TestGitRepo_MovingTag_OnHead(t *testing.T) {
	for _, kind := range tagKinds {
		t.Run(kind.name, func(t *testing.T) {
			f := movingMajorHistory(t, kind.tag)

			got := f.resolve()

			assert.Equal(t, "v2.1.0", got.version)
			assert.Equal(t, "v2.1.0", got.current)
			assert.Equal(t, "v2.0.0", got.previous)
			assertCommits(t, got.changelog, []string{"third"}, []string{"first", "second"})
		})
	}
}

func TestGitRepo_MovingTag_HeadAfterTag(t *testing.T) {
	for _, kind := range tagKinds {
		t.Run(kind.name, func(t *testing.T) {
			f := movingMajorHistory(t, kind.tag)
			f.commit("fourth")

			got := f.resolve()

			assert.Regexp(t, `^v2\.1\.0-1-g[0-9a-f]{7}$`, got.version)
			assert.Equal(t, "v2.1.0", got.previous)
			assertCommits(t, got.changelog, []string{"fourth"}, []string{"first", "second", "third"})
		})
	}
}

// The first release of a major has no older version of that major, so the
// moving tag beside it must not become its own previous version.
func TestGitRepo_MovingTag_FirstReleaseOfMajor(t *testing.T) {
	for _, moving := range [][]string{{"v2"}, {"v2", "v2.0"}} {
		t.Run(strings.Join(moving, " "), func(t *testing.T) {
			f := newTagFixture(t)
			f.commit("first")
			f.lightweight("v1.9.0")
			f.commit("second")
			f.commit("third")
			f.lightweight("v2.0.0")
			f.lightweight(moving...)

			got := f.resolve()

			assert.Equal(t, "v2.0.0", got.version)
			assert.Equal(t, "v1.9.0", got.previous)
			assertCommits(t, got.changelog, []string{"second", "third"}, []string{"first"})
		})
	}
}

func TestGitRepo_MovingTag_MovedPastCheckedOutRelease(t *testing.T) {
	f := movingMajorHistory(t, (*tagFixture).lightweight)
	f.git("checkout", "-q", "v2.0.0")

	got := f.resolve()

	assert.Equal(t, "v2.0.0", got.version)
	assert.Equal(t, "v1.9.0", got.previous)
}

func TestGitRepo_MovingTag_PushedItself(t *testing.T) {
	f := movingMajorHistory(t, (*tagFixture).lightweight)
	t.Setenv("GITHUB_REF", "refs/tags/v2")
	t.Setenv("GITHUB_REF_NAME", "v2")

	got := f.resolve()

	assert.Equal(t, "v2", got.version)
	assert.Equal(t, "v1.9.0", got.previous)
}

// A repo that releases "v2" and later "v2.0.1" has no moving tag: both are
// versions of their own.
func TestGitRepo_ShortTagAsRelease(t *testing.T) {
	f := newTagFixture(t)
	f.commit("first")
	f.lightweight("v1.0.0")
	f.commit("second")
	f.lightweight("v2")

	got := f.resolve()
	assert.Equal(t, "v2", got.version)
	assert.Equal(t, "v1.0.0", got.previous)

	f.commit("third")
	f.lightweight("v2.0.1")

	got = f.resolve()
	assert.Equal(t, "v2.0.1", got.version)
	assert.Equal(t, "v2", got.previous)
	assertCommits(t, got.changelog, []string{"third"}, []string{"first", "second"})

	f.commit("fourth")

	got = f.resolve()
	assert.Regexp(t, `^v2\.0\.1-1-g[0-9a-f]{7}$`, got.version)
}
