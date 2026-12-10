package release

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/github"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// release is the i-th release as GitHub reports it; its id is i+1.
func (f *fakeGitHub) release(i int) github.GitHubRelease {
	return github.GitHubRelease{
		GitHubReleasePayload: f.releases[i], Id: i + 1, Assets: f.assets,
		HtmlUrl: "https://github.com/o/r/releases/tag/" + f.releases[i].TagName,
	}
}

func (f *fakeGitHub) publishDraft(w http.ResponseWriter, path string) {
	id, err := strconv.Atoi(strings.TrimPrefix(path, "/"))
	if err != nil || id < 1 || id > len(f.releases) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	f.patches++
	f.releases[id-1].Draft = false
	_ = json.NewEncoder(w).Encode(f.release(id - 1))
}

// releaseJSON is the contents of every release.json asset.
const releaseJSON = `{"releases":[{"filename":"A-v1.1.0.zip"},{"filename":"A-v1.1.0-nolib.zip"}]}`

func withDrafts() Config {
	cfg := withAssets()
	cfg.GitHub = &GitHubConfig{Draft: true}
	return cfg
}

func addonAssets() []github.GitHubReleaseAsset {
	return []github.GitHubReleaseAsset{
		{Id: 1, Name: "release.json", State: "uploaded"},
		{Id: 2, Name: "A-v1.1.0.zip", State: "uploaded"},
		{Id: 3, Name: "A-v1.1.0-nolib.zip", State: "uploaded"},
	}
}

func (r publishRepo) finalize(cfg Config, tag string, dryRun bool) (string, error) {
	var out bytes.Buffer
	err := Finalize(cfg, tag, PublishOptions{
		Dir: r.dir, Repo: Repo{Host: "https://github.com", Owner: "o", Name: "r"},
		Host: r.api, DryRun: dryRun, Out: &out,
	})
	return out.String(), err
}

// publishOutput runs Publish as a workflow step and returns its step outputs.
func (r publishRepo) publishOutput(cfg Config) string {
	r.t.Helper()
	path := filepath.Join(r.t.TempDir(), "output")
	require.NoError(r.t, os.WriteFile(path, nil, 0o644))
	var out bytes.Buffer
	err := Publish(cfg, PublishOptions{
		Dir: r.dir, Repo: Repo{Host: "https://github.com", Owner: "o", Name: "r"},
		Host: r.api, Date: "2026-05-06", Output: path, Out: &out,
	})
	require.NoError(r.t, err, out.String())
	got, err := os.ReadFile(path)
	require.NoError(r.t, err)
	return string(got)
}

// newDraftRepo has v1.1.0 drafted, with one merged pull request in it.
func newDraftRepo(t *testing.T) publishRepo {
	t.Helper()
	r := newAnnounceRepo(t)
	r.write("dist/bin", "two")
	assert.Equal(t, "draft-tag=v1.1.0\n", r.publishOutput(withDrafts()))
	return r
}

func (r publishRepo) commentCount() int {
	r.gh.mu.Lock()
	defer r.gh.mu.Unlock()
	n := 0
	for _, item := range r.gh.items {
		n += len(item.comments)
	}
	return n
}

func TestPublishDraft(t *testing.T) {
	r := newDraftRepo(t)

	require.Equal(t, 2, r.releaseCount())
	assert.True(t, r.gh.releases[1].Draft)
	assert.Zero(t, r.commentCount(), "a draft is not announced")

	// A re-run hands the same draft on and makes nothing.
	before := r.refs()
	assert.Equal(t, "draft-tag=v1.1.0\n", r.publishOutput(withDrafts()))
	assert.Equal(t, before, r.refs())
	assert.Equal(t, 1, r.gh.posts)
}

// A re-run of the run that released starts from the commit before the release
// commit.
func TestPublishDraftRerunBehindTheReleaseCommit(t *testing.T) {
	r := newDraftRepo(t)
	r.run("reset", "-q", "--hard", "HEAD^")

	assert.Equal(t, "draft-tag=v1.1.0\n", r.publishOutput(withDrafts()))
	assert.Equal(t, 1, r.gh.posts)
}

func TestPublishPastAnOldDraft(t *testing.T) {
	r := newDraftRepo(t)
	r.commit("fix: later")
	r.run("push", "-q", "origin", "main")
	r.write("dist/bin", "three")

	assert.Equal(t, "draft-tag=v1.1.1\n", r.publishOutput(withDrafts()))
	require.Equal(t, 3, r.releaseCount())
	assert.True(t, r.gh.releases[1].Draft)
}

// A run that failed after drafting is made up for by the next push, even one
// that releases nothing.
func TestPublishDraftHandedOnByALaterRun(t *testing.T) {
	r := newDraftRepo(t)
	r.commit("chore: later")
	r.run("push", "-q", "origin", "main")

	assert.Equal(t, "draft-tag=v1.1.0\n", r.publishOutput(withDrafts()))
	assert.Equal(t, 1, r.gh.posts)
}

func TestPublishDraftNotWithoutOptIn(t *testing.T) {
	r := newPublishRepo(t)
	r.write("dist/bin", "two")

	assert.Empty(t, r.publishOutput(withAssets()))
	assert.False(t, r.gh.releases[1].Draft)
}

func TestFinalize(t *testing.T) {
	r := newDraftRepo(t)
	r.gh.assets = addonAssets()
	// Finalize runs from a checkout of the tag.
	r.run("checkout", "-q", "v1.1.0")

	out, err := r.finalize(withDrafts(), "v1.1.0", false)
	require.NoError(t, err, out)
	assert.False(t, r.gh.releases[1].Draft)
	r.assertAnnounced()

	comments := r.commentCount()
	out, err = r.finalize(withDrafts(), "v1.1.0", false)
	require.NoError(t, err, out)
	assert.Contains(t, out, "already published")
	assert.Equal(t, 1, r.gh.patches)
	assert.Equal(t, comments, r.commentCount())
}

func TestFinalizeRequiredAssets(t *testing.T) {
	r := newDraftRepo(t)
	finalize := func() error {
		var out bytes.Buffer
		return Finalize(withDrafts(), "v1.1.0", PublishOptions{
			Dir: r.dir, Repo: Repo{Host: "https://github.com", Owner: "o", Name: "r"},
			Host: r.api, Out: &out, RequiredAssets: []string{"tool_linux.zip", "tool_windows.zip"},
		})
	}
	linux := github.GitHubReleaseAsset{Id: 1, Name: "tool_linux.zip", State: "uploaded"}
	windows := github.GitHubReleaseAsset{Id: 2, Name: "tool_windows.zip", State: "uploaded"}

	r.gh.assets = []github.GitHubReleaseAsset{linux}
	assert.ErrorContains(t, finalize(), "stays a draft: tool_windows.zip is not attached")

	windows.State = "starter"
	r.gh.assets = []github.GitHubReleaseAsset{linux, windows}
	assert.ErrorContains(t, finalize(), "not fully uploaded")
	assert.Zero(t, r.gh.patches)

	windows.State = "uploaded"
	r.gh.assets = []github.GitHubReleaseAsset{linux, windows}
	require.NoError(t, finalize())
	assert.False(t, r.gh.releases[1].Draft)
	r.assertAnnounced()
}

func TestFinalizeDryRun(t *testing.T) {
	r := newDraftRepo(t)
	r.gh.assets = addonAssets()

	out, err := r.finalize(withDrafts(), "v1.1.0", true)
	require.NoError(t, err, out)
	assert.Contains(t, out, "would publish the draft release v1.1.0")
	assert.True(t, r.gh.releases[1].Draft)
	assert.Zero(t, r.commentCount())
}

func TestFinalizeNeedsTheAssets(t *testing.T) {
	r := newDraftRepo(t)
	for name, assets := range map[string][]github.GitHubReleaseAsset{
		"none":       nil,
		"no nolib":   addonAssets()[:2],
		"no json":    addonAssets()[1:],
		"unfinished": append(addonAssets(), github.GitHubReleaseAsset{Name: "x.zip", State: "starter"}),
	} {
		r.gh.assets = assets
		_, err := r.finalize(withDrafts(), "v1.1.0", false)
		assert.ErrorContains(t, err, "stays a draft", name)
	}
	assert.Zero(t, r.gh.patches)
}

func TestFinalizeNeedsEarlierTags(t *testing.T) {
	r := newDraftRepo(t)
	r.gh.assets = addonAssets()
	r.run("tag", "-d", "v1.0.0")

	_, err := r.finalize(withDrafts(), "v1.1.0", false)
	assert.ErrorContains(t, err, "tag v1.0.0 differs")
	assert.Zero(t, r.gh.patches)
}

func TestFinalizeRefuses(t *testing.T) {
	r := newDraftRepo(t)
	r.gh.assets = addonAssets()

	_, err := r.finalize(withAssets(), "v1.1.0", false)
	assert.ErrorContains(t, err, "github.draft: true")
	_, err = r.finalize(withDrafts(), "v9.0.0", false)
	assert.ErrorContains(t, err, "origin has no tag v9.0.0")
	assert.Zero(t, r.gh.patches)
}
