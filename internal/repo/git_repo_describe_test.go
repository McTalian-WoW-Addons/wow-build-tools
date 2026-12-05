package repo

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/McTalian/wow-build-tools/internal/tokens"
)

func (f *tagFixture) output(args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = f.dir
	out, err := cmd.Output()
	require.NoError(f.t, err, "git %v", args)
	return strings.TrimSpace(string(out))
}

func (f *tagFixture) shortHash() string {
	f.t.Helper()
	return f.output("rev-parse", "HEAD")[:7]
}

// assertUntagged checks the version of an untagged HEAD, which the project
// version and the version token must both carry.
func assertUntagged(t *testing.T, f *tagFixture, version, previous string) tagResult {
	t.Helper()
	gR, err := NewGitRepo(&Repo{repoRoot: f.dir})
	require.NoError(t, err)
	require.NoError(t, gR.GetInjectionValues(&tokens.SimpleTokenMap{}))
	assert.Equal(t, version, gR.GetProjectVersion())

	got := f.resolve()
	assert.Equal(t, version, got.version)
	assert.Empty(t, got.current)
	assert.Equal(t, previous, got.previous)
	return got
}

// untaggedHistory tags the first and second of four commits.
func untaggedHistory(t *testing.T, tag func(f *tagFixture, names ...string), first, second string) *tagFixture {
	t.Helper()
	f := newTagFixture(t)
	f.commit("first")
	if first != "" {
		tag(f, first)
	}
	f.commit("second")
	if second != "" {
		tag(f, second)
	}
	f.commit("third")
	f.commit("fourth")
	return f
}

func TestGitRepo_Untagged_NonAlphaTag(t *testing.T) {
	tests := []struct {
		name     string
		first    string
		second   string
		tag      string
		count    string
		included []string
		excluded []string
	}{
		{"beta only", "", "v1.0.0-beta1", "v1.0.0-beta1", "2", []string{"third", "fourth"}, []string{"first", "second"}},
		{"beta then alpha", "v1.0.0-beta1", "v1.0.0-alpha2", "v1.0.0-beta1", "3", []string{"second", "fourth"}, []string{"first"}},
		{"uppercase alpha", "v1.0.0-Beta1", "v1.0.0-ALPHA2", "v1.0.0-Beta1", "3", []string{"second", "fourth"}, []string{"first"}},
		{"newer beta than release", "v1.0.0", "v1.1.0-beta1", "v1.1.0-beta1", "2", []string{"third"}, []string{"second"}},
		{"newer alpha than release", "v1.0.0", "v1.1.0-alpha1", "v1.0.0", "3", []string{"second"}, []string{"first"}},
		{"nearest beats highest", "v2.0.0", "v1.0.1", "v1.0.1", "2", []string{"third"}, []string{"second"}},
	}
	for _, kind := range tagKinds {
		for _, tt := range tests {
			t.Run(kind.name+" "+tt.name, func(t *testing.T) {
				f := untaggedHistory(t, kind.tag, tt.first, tt.second)
				version := tt.tag + "-" + tt.count + "-g" + f.shortHash()

				got := assertUntagged(t, f, version, tt.tag)

				assertCommits(t, got.changelog, tt.included, tt.excluded)
				assert.Contains(t, got.changelog, "/compare/"+tt.tag+"..."+f.output("rev-parse", "HEAD"))
			})
		}
	}
}

func TestGitRepo_Untagged_OnlyAlphaTags(t *testing.T) {
	for _, kind := range tagKinds {
		for _, alpha := range []string{"v1.0.0-alpha1", "v1.0.0-Alpha1"} {
			t.Run(kind.name+" "+alpha, func(t *testing.T) {
				f := untaggedHistory(t, kind.tag, "", alpha)

				got := assertUntagged(t, f, alpha+"-2-g"+f.shortHash(), "")

				assertCommits(t, got.changelog, []string{"first", "second", "third", "fourth"}, nil)
				assert.Contains(t, got.changelog, "/commits/"+f.output("rev-parse", "HEAD"))
			})
		}
	}
}

func TestGitRepo_Untagged_NoTags(t *testing.T) {
	f := untaggedHistory(t, nil, "", "")

	assertUntagged(t, f, f.shortHash(), "")
}

func TestGitRepo_Untagged_NoReachableTag(t *testing.T) {
	f := newTagFixture(t)
	f.commit("first")
	f.git("checkout", "-q", "-b", "side")
	f.commit("side")
	f.lightweight("v9.0.0")
	f.git("checkout", "-q", "-")
	f.commit("second")

	got := assertUntagged(t, f, f.shortHash(), "")

	assertCommits(t, got.changelog, []string{"first", "second"}, []string{"side"})
}

// commitAt commits with its own date: git describe miscounts across a merge of
// commits made in the same second.
func (f *tagFixture) commitAt(second int, message string) {
	f.t.Helper()
	f.t.Setenv("GIT_COMMITTER_DATE", fmt.Sprintf("2026-01-01T00:00:%02dZ", second))
	f.commit(message)
}

// The tag and the commit count must match git describe across a merge, where the
// commits since a tag are not the commits walked before reaching it.
func TestGitRepo_Untagged_MergeMatchesGitDescribe(t *testing.T) {
	f := newTagFixture(t)
	f.commitAt(1, "first")
	f.lightweight("v1.0.0")
	f.git("checkout", "-q", "-b", "side")
	f.commitAt(2, "side one")
	f.commitAt(3, "side two")
	f.lightweight("v1.1.0-beta1")
	f.commitAt(4, "side three")
	f.git("checkout", "-q", "-")
	f.commitAt(5, "second")
	f.lightweight("v1.0.1-alpha1")
	f.commitAt(6, "third")
	f.t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:07Z")
	f.git("merge", "-q", "--no-ff", "-m", "merge", "side")

	expected := f.output("describe", "--tags", "--abbrev=7", "--exclude=*[Aa][Ll][Pp][Hh][Aa]*")

	assertUntagged(t, f, expected, "v1.1.0-beta1")
}
