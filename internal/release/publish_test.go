package release

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/github"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeGitHub serves the release endpoints that publishing uses.
type fakeGitHub struct {
	mu       sync.Mutex
	releases []github.GitHubReleasePayload
	// fail makes creating a release answer with this status.
	fail int
	// lose creates the release but answers with an error.
	lose  bool
	posts int
	// assets are reported for every release; patches counts publishing.
	assets  []github.GitHubReleaseAsset
	patches int
	// onLookup runs once, when the release of this tag is first asked for.
	lookupTag string
	onLookup  func()
	fakeIssues
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "token secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/repos/o/r/releases") {
		f.serveIssues(w, r)
		return
	}
	switch path := strings.TrimPrefix(r.URL.Path, "/repos/o/r/releases"); {
	case strings.HasPrefix(path, "/assets/"):
		_, _ = w.Write([]byte(releaseJSON))
	case r.Method == http.MethodPost && path == "":
		f.create(w, r)
	case r.Method == http.MethodPatch:
		f.publishDraft(w, path)
	case path == "":
		all := []github.GitHubRelease{}
		for i := range f.releases {
			all = append(all, f.release(i))
		}
		_ = json.NewEncoder(w).Encode(all)
	default:
		tag := strings.TrimPrefix(path, "/tags/")
		if tag == f.lookupTag && f.onLookup != nil {
			f.onLookup()
			f.onLookup = nil
		}
		for i, rel := range f.releases {
			if rel.TagName == tag && !rel.Draft {
				_ = json.NewEncoder(w).Encode(f.release(i))
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeGitHub) create(w http.ResponseWriter, r *http.Request) {
	f.posts++
	if f.fail != 0 {
		w.WriteHeader(f.fail)
		return
	}
	var payload github.GitHubReleasePayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.releases = append(f.releases, payload)
	if f.lose {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(payload)
}

// publishRepo is a clone with a bare origin, released once as v1.0.0.
type publishRepo struct {
	testGit
	origin testGit
	gh     *fakeGitHub
	api    github.ReleaseAPI
}

func newPublishRepo(t *testing.T) publishRepo {
	t.Helper()
	// The identity of release commits must not depend on where the tests run.
	for _, v := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(v, "")
	}
	g := newTestGit(t)
	origin := testGit{t: t, dir: t.TempDir()}
	origin.run("init", "-q", "--bare", "-b", "main")
	g.run("config", "core.hooksPath", "/dev/null")
	g.run("remote", "add", "origin", origin.dir)
	g.write(".gitignore", "dist/*\n")
	g.write("dist/bin", "one")
	g.run("add", "--force", ".gitignore", "dist/bin")
	g.commit("chore: start")
	g.run("tag", "v1.0.0")
	g.commit("feat: shiny")
	g.run("push", "-q", "origin", "main", "v1.0.0")

	gh := &fakeGitHub{releases: []github.GitHubReleasePayload{{TagName: "v1.0.0"}}}
	server := httptest.NewServer(gh)
	t.Cleanup(server.Close)
	return publishRepo{testGit: g, origin: origin, gh: gh,
		api: github.ReleaseAPI{BaseURL: server.URL, Token: "secret", Slug: "o/r"}}
}

func (g testGit) write(name, content string) {
	g.t.Helper()
	path := filepath.Join(g.dir, name)
	require.NoError(g.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(g.t, os.WriteFile(path, []byte(content), 0o644))
}

// withAssets is a config that commits dist/bin, as wow-build-tools' own does.
func withAssets() Config {
	cfg := DefaultConfig()
	cfg.Git = &GitConfig{Assets: []string{"dist/bin"}, Message: "chore(release): ${nextRelease.version} [skip ci]"}
	return cfg
}

func (r publishRepo) publish(cfg Config, dryRun bool) (string, error) {
	var out bytes.Buffer
	err := Publish(cfg, PublishOptions{
		Dir: r.dir, Repo: Repo{Host: "https://github.com", Owner: "o", Name: "r"},
		Host: r.api, Date: "2026-05-06", DryRun: dryRun, Out: &out,
	})
	return out.String(), err
}

func (r publishRepo) mustPublish(cfg Config) string {
	r.t.Helper()
	out, err := r.publish(cfg, false)
	require.NoError(r.t, err, out)
	return out
}

// refs describes everything origin holds.
func (r publishRepo) refs() string { return r.origin.run("for-each-ref") }

func (r publishRepo) releaseCount() int {
	r.gh.mu.Lock()
	defer r.gh.mu.Unlock()
	return len(r.gh.releases)
}

// assertReleased checks that v1.1.0 is complete, once, on a release commit
// that follows parent.
func (r publishRepo) assertReleased(parent string) {
	r.t.Helper()
	commit := r.origin.run("rev-parse", "refs/tags/v1.1.0")
	assert.Equal(r.t, parent, r.origin.run("rev-parse", commit+"^"))
	assert.Equal(r.t, "chore(release): 1.1.0 [skip ci]", r.origin.run("log", "-1", "--format=%s", commit))
	assert.Equal(r.t, "1", r.origin.run("rev-list", "--count", parent+"..main", "--grep=chore(release)"))
	require.Equal(r.t, 2, r.releaseCount())
	assert.Equal(r.t, "v1.1.0", r.gh.releases[1].TagName)
}

func TestPublishWithReleaseCommit(t *testing.T) {
	r := newPublishRepo(t)
	head := r.run("rev-parse", "HEAD")
	r.write("dist/bin", "two")
	r.write("dist/other", "not an asset")
	r.write("untracked", "left alone")

	r.mustPublish(withAssets())

	r.assertReleased(head)
	commit := r.origin.run("rev-parse", "main")
	assert.Equal(t, commit, r.origin.run("rev-parse", "refs/tags/v1.1.0"))
	assert.Equal(t, "dist/bin", r.origin.run("diff-tree", "-r", "--no-commit-id", "--name-only", commit))
	assert.Equal(t, "two", r.origin.run("show", commit+":dist/bin"))
	assert.Equal(t, commitName+" <"+commitEmail+">", r.origin.run("log", "-1", "--format=%an <%ae>", commit))
	assert.Equal(t, commit, r.run("rev-parse", "HEAD"))
	assert.Equal(t, commit, r.run("rev-parse", "v1.1.0"))
	assert.Empty(t, r.run("status", "--porcelain", "--untracked-files=no"))

	got := r.gh.releases[1]
	assert.Equal(t, "v1.1.0", got.Name)
	assert.Equal(t, "main", got.TargetCommitish)
	assert.False(t, got.Draft)
	assert.False(t, got.Prerelease)
	assert.Contains(t, got.Body, "## [1.1.0](https://github.com/o/r/compare/v1.0.0...v1.1.0) (2026-05-06)")
	assert.Contains(t, got.Body, "shiny")

	// A second run has nothing left to do.
	before := r.refs()
	out := r.mustPublish(withAssets())
	assert.Contains(t, out, "no release")
	assert.Equal(t, before, r.refs())
	assert.Equal(t, 1, r.gh.posts)
}

func TestPublishTagsHeadWithoutReleaseCommit(t *testing.T) {
	for name, cfg := range map[string]Config{"no git section": DefaultConfig(), "unchanged assets": withAssets()} {
		r := newPublishRepo(t)
		head := r.run("rev-parse", "HEAD")
		r.mustPublish(cfg)
		assert.Equal(t, head, r.origin.run("rev-parse", "main"), name)
		assert.Equal(t, head, r.origin.run("rev-parse", "refs/tags/v1.1.0"), name)
		assert.Equal(t, 2, r.releaseCount(), name)
	}
}

func TestPublishDryRunChangesNothing(t *testing.T) {
	r := newPublishRepo(t)
	r.write("dist/bin", "two")
	state := func() string {
		return r.refs() + r.run("for-each-ref") + r.run("status", "--porcelain") + r.run("count-objects")
	}
	before := state()

	out, err := r.publish(withAssets(), true)

	require.NoError(t, err)
	for _, want := range []string{
		"dry run", "releasing 1.1.0 (minor bump from v1.0.0)", "feat: shiny",
		"would commit", "chore(release): 1.1.0 [skip ci]", "file: dist/bin",
		"would push to origin, atomically: the release commit:refs/heads/main and the release commit:refs/tags/v1.1.0",
		"would create the GitHub release: tag_name v1.1.0", "## [1.1.0]", "push access to origin: ok",
	} {
		assert.Contains(t, out, want)
	}
	assert.Equal(t, before, state())
	assert.Zero(t, r.gh.posts)
}

func TestPublishFailedPushLeavesNothing(t *testing.T) {
	r := newPublishRepo(t)
	r.write("dist/bin", "two")
	hook := filepath.Join(r.origin.dir, "hooks", "update")
	// Refusing only the tag shows that the commit does not go without it.
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\ncase \"$1\" in refs/tags/*) exit 1 ;; esac\n"), 0o755))
	r.origin.run("config", "core.hooksPath", filepath.Dir(hook))
	before, local := r.refs(), r.run("for-each-ref")

	_, err := r.publish(withAssets(), false)

	require.ErrorContains(t, err, "pushing v1.1.0")
	assert.Equal(t, before, r.refs())
	assert.Equal(t, local, r.run("for-each-ref"))
	assert.Zero(t, r.gh.posts)
}

// TestPublishResumes re-runs after each way a run can stop part way, both from
// a fresh checkout of the branch tip and from the commit the first run released,
// as re-running a workflow does.
func TestPublishResumes(t *testing.T) {
	states := map[string]func(r publishRepo){
		"tag without release": func(r publishRepo) {
			r.gh.fail = http.StatusInternalServerError
			_, err := r.publish(withAssets(), false)
			require.ErrorContains(r.t, err, "run this again to finish")
			r.gh.fail = 0
		},
		"commit without tag": func(r publishRepo) {
			r.run("add", "--force", "dist/bin")
			r.run("commit", "-q", "-m", "chore(release): 1.1.0 [skip ci]")
			r.run("push", "-q", "origin", "main")
		},
		"complete": func(r publishRepo) { r.mustPublish(withAssets()) },
	}
	for name, stop := range states {
		for _, rerun := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				r := newPublishRepo(t)
				head := r.run("rev-parse", "HEAD")
				r.write("dist/bin", "two")
				stop(r)
				if rerun {
					r.run("reset", "-q", "--hard", head)
					// A re-run builds the assets again.
					r.write("dist/bin", "three")
				}

				r.mustPublish(withAssets())

				r.assertReleased(head)
				before := r.refs()
				r.mustPublish(withAssets())
				assert.Equal(t, before, r.refs())
				assert.Equal(t, 2, r.releaseCount())
			})
		}
	}
}

func TestPublishResumeDryRun(t *testing.T) {
	r := newPublishRepo(t)
	head := r.run("rev-parse", "HEAD")
	r.write("dist/bin", "two")
	r.run("add", "--force", "dist/bin")
	r.run("commit", "-q", "-m", "chore(release): 1.1.0 [skip ci]")
	r.run("push", "-q", "origin", "main")
	r.run("reset", "-q", "--hard", head)
	before := r.refs()

	out, err := r.publish(withAssets(), true)

	require.NoError(t, err)
	assert.Contains(t, out, "finishing the unfinished release v1.1.0")
	assert.Contains(t, out, "would push to origin")
	assert.Contains(t, out, "push access not checked")
	assert.Equal(t, before, r.refs())
	assert.Zero(t, r.gh.posts)
}

// elsewhere is another clone of the origin, as a concurrent run has.
func (r publishRepo) elsewhere() publishRepo {
	r.t.Helper()
	other := testGit{t: r.t, dir: r.t.TempDir()}
	other.run("clone", "-q", r.origin.dir, ".")
	other.run("config", "core.hooksPath", "/dev/null")
	r.testGit = other
	return r
}

const movedNotice = "::notice::nothing released: origin/main"

func (r publishRepo) publishInActions(cfg Config, dryRun bool) (string, error) {
	var out bytes.Buffer
	err := Publish(cfg, PublishOptions{
		Dir: r.dir, Repo: Repo{Host: "https://github.com", Owner: "o", Name: "r"},
		Host: r.api, Date: "2026-05-06", DryRun: dryRun, Actions: true, Out: &out,
	})
	return out.String(), err
}

func TestPublishBranchMoved(t *testing.T) {
	cases := map[string]func(other publishRepo){
		"new commit": func(other publishRepo) {
			other.commit("fix: elsewhere")
			other.run("push", "-q", "origin", "main")
		},
		// The tag of the other run's release is not in this clone.
		"released elsewhere": func(other publishRepo) {
			other.commit("fix: elsewhere")
			other.run("push", "-q", "origin", "main")
			other.mustPublish(DefaultConfig())
		},
	}
	for name, move := range cases {
		for _, dryRun := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				r := newPublishRepo(t)
				head := r.run("rev-parse", "HEAD")
				move(r.elsewhere())
				r.write("dist/bin", "two")
				before, posts := r.refs(), r.gh.posts

				out, err := r.publishInActions(withAssets(), dryRun)

				require.NoError(t, err, out)
				assert.Contains(t, out, movedNotice)
				assert.Equal(t, before, r.refs())
				assert.Equal(t, posts, r.gh.posts)
				assert.Equal(t, head, r.run("rev-parse", "HEAD"))

				out, err = r.publish(withAssets(), dryRun)
				require.NoError(t, err, out)
				assert.Contains(t, out, "has moved past HEAD")
				assert.NotContains(t, out, "::notice::")
			})
		}
	}
}

func TestPublishBranchMovesBeforeThePush(t *testing.T) {
	r := newPublishRepo(t)
	other := r.elsewhere()
	r.write("dist/bin", "two")
	local := r.run("for-each-ref", "refs/heads", "refs/tags")
	r.gh.lookupTag = "v1.1.0"
	r.gh.onLookup = func() {
		other.commit("fix: meanwhile")
		other.run("push", "-q", "origin", "main")
	}

	out, err := r.publishInActions(withAssets(), false)

	require.NoError(t, err, out)
	assert.Contains(t, out, movedNotice)
	assert.NotContains(t, r.refs(), "v1.1.0")
	assert.Equal(t, local, r.run("for-each-ref", "refs/heads", "refs/tags"))
	assert.Zero(t, r.gh.posts)
}

// TestPublishBranchMovedWithUnfinishedRelease checks that a release missing
// from GitHub is not passed over when this run cannot finish it.
func TestPublishBranchMovedWithUnfinishedRelease(t *testing.T) {
	for name, releaseHead := range map[string]bool{"HEAD unreleased": false, "HEAD released": true} {
		t.Run(name, func(t *testing.T) {
			r := newPublishRepo(t)
			if releaseHead {
				r.mustPublish(DefaultConfig())
			}
			other := r.elsewhere()
			other.commit("chore: filler")
			other.commit("fix: elsewhere")
			other.run("push", "-q", "origin", "main")
			r.gh.fail = http.StatusInternalServerError
			_, err := other.publish(DefaultConfig(), false)
			require.Error(t, err)
			r.gh.fail = 0
			posts := r.gh.posts

			out, err := r.publishInActions(DefaultConfig(), false)

			require.ErrorContains(t, err, "has no GitHub release and this run cannot finish it", out)
			assert.NotContains(t, out, movedNotice)
			assert.Equal(t, posts, r.gh.posts)
		})
	}
}

func TestPublishLeavesLaterCommitsForTheNextRun(t *testing.T) {
	r := newPublishRepo(t)
	r.run("commit", "-q", "--allow-empty", "-m", "chore: filler")
	r.write("dist/bin", "two")
	r.run("add", "--force", "dist/bin")
	r.run("commit", "-q", "-m", "chore(release): 1.1.0 [skip ci]")
	release := r.run("rev-parse", "HEAD")
	r.commit("fix: later")
	r.run("push", "-q", "origin", "main")

	out := r.mustPublish(withAssets())

	assert.Contains(t, out, "left for the next run")
	assert.Equal(t, release, r.origin.run("rev-parse", "refs/tags/v1.1.0"))
	r.mustPublish(withAssets())
	assert.Equal(t, r.origin.run("rev-parse", "main"), r.origin.run("rev-parse", "refs/tags/v1.1.1"))
	assert.NotContains(t, r.gh.releases[2].Body, "shiny")
}

func TestPublishTagWithoutReleaseAfterBranchMoved(t *testing.T) {
	r := newPublishRepo(t)
	head := r.run("rev-parse", "HEAD")
	r.gh.fail = http.StatusInternalServerError
	_, err := r.publish(DefaultConfig(), false)
	require.Error(t, err)
	r.gh.fail = 0
	r.commit("fix: later")
	r.run("push", "-q", "origin", "main")

	_, err = r.publish(DefaultConfig(), false)
	require.ErrorContains(t, err, "tag v1.1.0 has no GitHub release")
	assert.Equal(t, 1, r.releaseCount())

	// Re-running the run that tagged it completes it.
	r.run("reset", "-q", "--hard", head)
	r.mustPublish(DefaultConfig())
	require.Equal(t, 2, r.releaseCount())
	assert.NotContains(t, r.gh.releases[1].Body, "later")
}

func TestPublishOldRerunDoesNotPublishBehindNewerRelease(t *testing.T) {
	r := newPublishRepo(t)
	head := r.run("rev-parse", "HEAD")
	r.mustPublish(DefaultConfig())
	r.commit("fix: later")
	r.run("push", "-q", "origin", "main")
	r.mustPublish(DefaultConfig())
	r.gh.releases = append(r.gh.releases[:1], r.gh.releases[2:]...)
	r.run("reset", "-q", "--hard", head)

	_, err := r.publish(DefaultConfig(), false)

	require.ErrorContains(t, err, "v1.1.1 is newer")
	assert.Equal(t, 2, r.releaseCount())
}

func TestPublishLostAnswer(t *testing.T) {
	r := newPublishRepo(t)
	r.gh.lose = true
	r.mustPublish(DefaultConfig())
	assert.Equal(t, 2, r.releaseCount())
}

func TestPublishRefuses(t *testing.T) {
	cases := map[string]struct {
		setup func(r publishRepo)
		want  string
	}{
		"other branch":    {func(r publishRepo) { r.run("checkout", "-q", "-b", "next") }, `refusing to release from "next"`},
		"detached":        {func(r publishRepo) { r.run("checkout", "-q", "--detach") }, "detached HEAD"},
		"dirty":           {func(r publishRepo) { r.write(".gitignore", "changed\n") }, "dirty working tree"},
		"unpushed commit": {func(r publishRepo) { r.commit("fix: local") }, "is not the tip"},
		"diverged": {func(r publishRepo) {
			r.commit("fix: remote")
			r.run("push", "-q", "origin", "main")
			r.run("reset", "-q", "--hard", "HEAD^")
			r.commit("fix: local")
		}, "the branch does not contain it"},
		"local tag":  {func(r publishRepo) { r.run("tag", "v5.0.0") }, "exists only in this clone"},
		"remote tag": {func(r publishRepo) { r.run("tag", "-d", "v1.0.0") }, "differs between origin and this clone"},
		"tag taken": {func(r publishRepo) {
			r.run("checkout", "-q", "-b", "side")
			r.commit("chore: side")
			r.run("tag", "v1.1.0")
			r.run("push", "-q", "origin", "v1.1.0")
			r.run("checkout", "-q", "main")
		}, "tag v1.1.0 already exists"},
		"draft": {func(r publishRepo) {
			r.gh.releases = append(r.gh.releases, github.GitHubReleasePayload{TagName: "v1.1.0", Draft: true})
		}, "draft release for v1.1.0"},
		"release without tag": {func(r publishRepo) {
			r.gh.releases = append(r.gh.releases, github.GitHubReleasePayload{TagName: "v1.1.0"})
		}, "although the tag does not exist"},
		"wrong release commit": {func(r publishRepo) {
			r.write("dist/bin", "two")
			r.run("add", "--force", "dist/bin")
			r.run("commit", "-q", "-m", "chore(release): 7.0.0 [skip ci]")
			r.run("push", "-q", "origin", "main")
		}, "records release 7.0.0"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newPublishRepo(t)
			c.setup(r)
			before := r.refs()
			for _, dryRun := range []bool{true, false} {
				_, err := r.publish(withAssets(), dryRun)
				assert.ErrorContains(t, err, c.want)
			}
			assert.Equal(t, before, r.refs())
			assert.Zero(t, r.gh.posts)
		})
	}
}

func TestPublishAPIErrorStopsBeforePushing(t *testing.T) {
	r := newPublishRepo(t)
	r.api.Token = "wrong"
	before := r.refs()
	_, err := r.publish(DefaultConfig(), false)
	require.ErrorContains(t, err, "GitHub answered 401")
	assert.Equal(t, before, r.refs())
}

func TestPublishWithoutGitHub(t *testing.T) {
	r := newPublishRepo(t)
	cfg := DefaultConfig()
	cfg.GitHub = nil
	out := r.mustPublish(cfg)
	assert.Contains(t, out, "no GitHub release")
	assert.Contains(t, r.refs(), "refs/tags/v1.1.0")
	assert.Zero(t, r.gh.posts)
}

func TestPublishDryRunChecksPushWithNothingToRelease(t *testing.T) {
	r := newPublishRepo(t)
	r.mustPublish(DefaultConfig())

	out, err := r.publish(DefaultConfig(), true)

	require.NoError(t, err)
	assert.Contains(t, out, "no release")
	assert.Contains(t, out, "push access to origin: ok")

	r.run("remote", "set-url", "--push", "origin", t.TempDir())
	_, err = r.publish(DefaultConfig(), true)
	assert.ErrorContains(t, err, "would not accept a push")
}

func TestPublishDryRunWithoutToken(t *testing.T) {
	r := newPublishRepo(t)
	var out bytes.Buffer
	err := Publish(DefaultConfig(), PublishOptions{Dir: r.dir, DryRun: true, Out: &out})
	require.NoError(t, err)
	assert.Contains(t, out.String(), "GitHub is not asked")
	assert.Contains(t, out.String(), "would create the GitHub release")

	err = Publish(DefaultConfig(), PublishOptions{Dir: r.dir, Out: &out})
	assert.ErrorContains(t, err, "GITHUB_TOKEN")
}

func TestPublishUnsupportedConfig(t *testing.T) {
	assets := DefaultConfig()
	assets.GitHub = &GitHubConfig{Assets: []Asset{{Path: "x"}}}
	cases := map[string]Config{"github.assets": assets}
	for want, message := range map[string]string{
		"unsupported placeholder": "release ${nextRelease.version} ${nextRelease.channel}",
		"only ${...}":             "release <%= nextRelease.version %>",
		"first line needs":        "release\n\n${nextRelease.version}",
	} {
		cfg := withAssets()
		cfg.Git.Message = message
		cases[want] = cfg
	}
	negated := withAssets()
	negated.Git.Assets = []string{"!x"}
	cases["negated pattern"] = negated
	for want, cfg := range cases {
		assert.ErrorContains(t, Publish(cfg, PublishOptions{DryRun: true}), want)
	}
}

func TestCheckReleaseBranch(t *testing.T) {
	migrated := Config{Branches: []string{"master", "main", "next"}}
	for _, c := range []struct {
		cfg              Config
		branch, fallback string
		ok               bool
	}{
		{DefaultConfig(), "main", "", true},
		{DefaultConfig(), "1.x", "main", false},
		{migrated, "main", "main", true},
		{migrated, "next", "main", false},
		{Config{Branches: []string{"trunk"}}, "trunk", "main", true},
		{Config{}, "main", "main", false},
	} {
		assert.Equal(t, c.ok, checkReleaseBranch(c.cfg, c.branch, c.fallback) == nil, "%v %s", c.cfg.Branches, c.branch)
	}
}

func TestReleaseMessage(t *testing.T) {
	j := job{version: "1.2.3", tag: "v1.2.3", notes: "## notes ${x}"}
	template := "chore(${branch}): ${nextRelease.gitTag} is ${nextRelease.version} [skip ci]\n\n${nextRelease.notes}"
	got := renderMessage(template, messageValues(j, "main", "v1.2.2", "patch"))
	assert.Equal(t, "chore(main): v1.2.3 is 1.2.3 [skip ci]\n\n## notes ${x}", got)
	header, _, _ := strings.Cut(got, "\n")
	assert.Equal(t, []string{header, "1.2.3"}, releaseSubjectRe(template).FindStringSubmatch(header))
}

func TestAuthEnv(t *testing.T) {
	env := authEnv("https://github.com/o/r.git", "tok", "1")
	header := "AUTHORIZATION: basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:tok"))
	assert.Equal(t, []string{
		"GIT_CONFIG_KEY_1=http.https://github.com/.extraheader", "GIT_CONFIG_VALUE_1=",
		"GIT_CONFIG_KEY_2=http.https://github.com/.extraheader", "GIT_CONFIG_VALUE_2=" + header,
		"GIT_CONFIG_COUNT=3",
	}, env)
	assert.Empty(t, authEnv("git@github.com:o/r.git", "tok", ""))
	assert.Empty(t, authEnv("https://github.com/o/r.git", "", ""))
}
