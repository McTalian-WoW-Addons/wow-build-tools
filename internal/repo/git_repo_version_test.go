package repo

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGitRepo_SuffixedTag_HeadAfterTag(t *testing.T) {
	for _, kind := range tagKinds {
		t.Run(kind.name, func(t *testing.T) {
			f := newTagFixture(t)
			f.commit("first")
			kind.tag(f, "v1.0.0")
			f.commit("second")
			kind.tag(f, "v1.0.1-rc1")
			f.commit("third")
			kind.tag(f, "v1.0.2")
			f.commit("fourth")

			got := f.resolve()

			assert.Regexp(t, `^v1\.0\.2-1-g[0-9a-f]{7}$`, got.version)
			assert.Equal(t, "v1.0.2", got.previous)
			assertCommits(t, got.changelog, []string{"fourth"}, []string{"third"})
		})
	}
}

func TestGitRepo_SuffixedTag_OnHead(t *testing.T) {
	for _, kind := range tagKinds {
		t.Run(kind.name, func(t *testing.T) {
			f := newTagFixture(t)
			f.commit("first")
			kind.tag(f, "v1.0.0")
			f.commit("second")
			kind.tag(f, "v1.0.1-rc1")

			got := f.resolve()
			assert.Equal(t, "v1.0.1-rc1", got.version)
			assert.Equal(t, "v1.0.0", got.previous)

			f.commit("third")
			kind.tag(f, "v1.0.1")

			got = f.resolve()
			assert.Equal(t, "v1.0.1", got.version)
			assert.Equal(t, "v1.0.1-rc1", got.previous)
			assertCommits(t, got.changelog, []string{"third"}, []string{"first", "second"})
		})
	}
}

func TestGitRepo_NonVersionTags(t *testing.T) {
	f := newTagFixture(t)
	f.commit("first")
	f.lightweight("archive/old", "v1.0.0")
	f.commit("second")
	f.lightweight("nightly")
	f.commit("third")
	f.lightweight("v1.0.1", "latest")

	got := f.resolve()
	assert.Equal(t, "v1.0.1", got.version)
	assert.Equal(t, "v1.0.0", got.previous)
	assertCommits(t, got.changelog, []string{"second", "third"}, []string{"first"})

	f.commit("fourth")

	got = f.resolve()
	assert.Regexp(t, `^v1\.0\.1-1-g[0-9a-f]{7}$`, got.version)

	f.lightweight("snapshot")

	got = f.resolve()
	assert.Equal(t, "snapshot", got.version)
	assert.Equal(t, "v1.0.1", got.previous)
	assertCommits(t, got.changelog, []string{"fourth"}, []string{"third"})
}

func TestGitRepo_OnlyNonVersionTags(t *testing.T) {
	f := newTagFixture(t)
	f.commit("first")
	f.lightweight("r2")
	f.commit("second")
	f.lightweight("r10")

	got := f.resolve()
	assert.Equal(t, "r10", got.version)
	assert.Equal(t, "r2", got.previous)

	f.commit("third")

	got = f.resolve()
	assert.Regexp(t, `^r10-1-g[0-9a-f]{7}$`, got.version)
}

// preReleaseHistory tags a release, a beta and an alpha on one commit each,
// then leaves a fourth commit for the test to tag.
func preReleaseHistory(t *testing.T, tag func(f *tagFixture, names ...string)) *tagFixture {
	t.Helper()
	f := newTagFixture(t)
	f.commit("first")
	tag(f, "v1.0.0")
	f.commit("second")
	tag(f, "v1.1.0-beta.1")
	f.commit("third")
	tag(f, "v1.1.0-beta.2-alpha.1")
	f.commit("fourth")
	return f
}

func TestGitRepo_PreReleaseTag_OnHead(t *testing.T) {
	tests := []struct {
		head     string
		previous string
		included []string
		excluded []string
	}{
		{"v1.1.0-beta.2", "v1.1.0-beta.1", []string{"third", "fourth"}, []string{"first", "second"}},
		{"v1.1.0-beta.3-alpha.1", "v1.1.0-beta.1", []string{"third", "fourth"}, []string{"first", "second"}},
		{"v1.1.0", "v1.0.0", []string{"second", "third", "fourth"}, []string{"first"}},
	}
	for _, kind := range tagKinds {
		for _, tt := range tests {
			t.Run(kind.name+" "+tt.head, func(t *testing.T) {
				f := preReleaseHistory(t, kind.tag)
				kind.tag(f, tt.head)

				got := f.resolve()

				assert.Equal(t, tt.head, got.version)
				assert.Equal(t, tt.head, got.current)
				assert.Equal(t, tt.previous, got.previous)
				assertCommits(t, got.changelog, tt.included, tt.excluded)
				assert.Contains(t, got.changelog, "/compare/"+tt.previous+"..."+tt.head)
			})
		}
	}
}

func TestGitRepo_PreReleaseTag_SinceRelease(t *testing.T) {
	for _, head := range []string{"v1.0.1-alpha", "v1.0.1-beta", "alpha-7"} {
		t.Run(head, func(t *testing.T) {
			f := newTagFixture(t)
			f.commit("first")
			f.lightweight("v1.0.0")
			f.commit("second")
			f.lightweight("v1.0.1-alpha.0")
			f.commit("third")
			f.lightweight(head)

			got := f.resolve()

			assert.Equal(t, "v1.0.0", got.previous)
			assertCommits(t, got.changelog, []string{"second", "third"}, []string{"first"})
		})
	}
}

// A pre-release sharing its commit with another tag must not end its own
// changelog there.
func TestGitRepo_PreReleaseTag_SharedCommit(t *testing.T) {
	f := newTagFixture(t)
	f.commit("first")
	f.lightweight("v1.0.0")
	f.commit("second")
	f.lightweight("v1.0.1-beta.1", "v1.0.1-beta.2")
	t.Setenv("GITHUB_REF", "refs/tags/v1.0.1-beta.2")
	t.Setenv("GITHUB_REF_NAME", "v1.0.1-beta.2")

	got := f.resolve()

	assert.Equal(t, "v1.0.1-beta.2", got.version)
	assert.Equal(t, "v1.0.0", got.previous)
	assertCommits(t, got.changelog, []string{"second"}, []string{"first"})
}

func TestSortTagNameHashes_SuffixesAndNonVersions(t *testing.T) {
	expected := []string{
		"v2.0.0", "v2.0.0-rc10", "v2.0.0-rc2", "v2.0.0-beta", "v2.0.0-alpha",
		"v2", "v1.0.2", "v1.0.1", "v1.0.1-rc1", "v1.0.0+build.1", "v1.0.0", "v1.0.0-1",
		"nightly", "archive/old",
	}
	for offset := range expected {
		input := append(append([]string{}, expected[offset:]...), expected[:offset]...)
		tags := make([]tagNameHash, len(input))
		for i, name := range input {
			tags[i] = tagNameHash{Name: name}
		}

		assert.NotPanics(t, func() { sortTagNameHashes(tags) })

		result := make([]string, len(tags))
		for i, tag := range tags {
			result[i] = tag.Name
		}
		assert.Equal(t, expected, result, "input %v", input)
	}
}

// Alpha and beta are recognized in any case, as the BigWigs packager lowercases
// the tag before looking for them.
func TestGitRepo_PreReleaseTag_AnyCase(t *testing.T) {
	tests := []struct {
		head     string
		previous string
		included []string
		excluded []string
	}{
		{"v1.1.0-Beta.2", "v1.1.0-beta.1", []string{"third", "fourth"}, []string{"first", "second"}},
		{"v1.1.0-BETA.3-Alpha.1", "v1.1.0-beta.1", []string{"third", "fourth"}, []string{"first", "second"}},
	}
	for _, kind := range tagKinds {
		for _, tt := range tests {
			t.Run(kind.name+" "+tt.head, func(t *testing.T) {
				f := preReleaseHistory(t, kind.tag)
				kind.tag(f, tt.head)

				got := f.resolve()

				assert.Equal(t, tt.previous, got.previous)
				assertCommits(t, got.changelog, tt.included, tt.excluded)
			})
		}
	}
}

// A mixed-case pre-release tag on an earlier commit is not a release, so a
// release does not start its changelog there.
func TestGitRepo_PreReleaseTag_AnyCaseIsNotPrevious(t *testing.T) {
	f := newTagFixture(t)
	f.commit("first")
	f.lightweight("v1.0.0")
	f.commit("second")
	f.lightweight("v1.1.0-Beta1")
	f.commit("third")
	f.lightweight("v1.1.0-ALPHA1")
	f.commit("fourth")
	f.lightweight("v1.1.0")

	got := f.resolve()

	assert.Equal(t, "v1.0.0", got.previous)
	assertCommits(t, got.changelog, []string{"second", "third", "fourth"}, []string{"first"})
}
