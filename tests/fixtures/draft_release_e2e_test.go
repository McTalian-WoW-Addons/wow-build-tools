//go:build linux

package fixtures_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeAsset struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	State    string `json:"state"`
	contents []byte
}

type fakeRelease struct {
	ID         int          `json:"id"`
	Tag        string       `json:"tag_name"`
	Name       string       `json:"name"`
	Body       string       `json:"body"`
	Draft      bool         `json:"draft"`
	Prerelease bool         `json:"prerelease"`
	Assets     []*fakeAsset `json:"assets"`
}

// githubReleases serves one repository's releases, as far as a release needs.
type githubReleases struct {
	releases []*fakeRelease
	assets   int
}

func answer(status int, body any) reply {
	encoded, err := json.Marshal(body)
	if err != nil {
		return reply{status: http.StatusInternalServerError}
	}
	return reply{status, string(encoded)}
}

func (g *githubReleases) byID(id string) *fakeRelease {
	for _, r := range g.releases {
		if strconv.Itoa(r.ID) == id {
			return r
		}
	}
	return nil
}

func (g *githubReleases) asset(id string) *fakeAsset {
	for _, r := range g.releases {
		for _, a := range r.Assets {
			if strconv.Itoa(a.ID) == id {
				return a
			}
		}
	}
	return nil
}

// byTag leaves drafts out, as GitHub does.
func (g *githubReleases) byTag(tag string) reply {
	for _, r := range g.releases {
		if r.Tag == tag && !r.Draft {
			return answer(http.StatusOK, r)
		}
	}
	return reply{status: http.StatusNotFound}
}

func (g *githubReleases) serve(r request) reply {
	method, address, _ := strings.Cut(r.route, " ")
	_, path, found := strings.Cut(address, "/repos/o/addon/")
	if !found {
		return reply{status: http.StatusForbidden}
	}
	parts := strings.Split(path, "/")
	switch {
	case method == "GET" && parts[0] == "commits":
		return answer(http.StatusOK, []any{})
	case method == "GET" && path == "releases":
		return answer(http.StatusOK, g.releases)
	case method == "POST" && path == "releases":
		created := &fakeRelease{ID: len(g.releases) + 1}
		_ = json.Unmarshal(r.body, created)
		g.releases = append(g.releases, created)
		return answer(http.StatusCreated, created)
	case len(parts) == 3 && parts[1] == "tags":
		return g.byTag(parts[2])
	case len(parts) == 3 && parts[1] == "assets" && method == "GET":
		return reply{http.StatusOK, string(g.asset(parts[2]).contents)}
	case len(parts) == 2 && method == "PATCH":
		release := g.byID(parts[1])
		_ = json.Unmarshal(r.body, release)
		return answer(http.StatusOK, release)
	case len(parts) == 3 && parts[2] == "assets":
		return g.releaseAssets(method, g.byID(parts[1]), r)
	}
	return reply{status: http.StatusForbidden}
}

func (g *githubReleases) releaseAssets(method string, release *fakeRelease, r request) reply {
	if method == "GET" {
		return answer(http.StatusOK, release.Assets)
	}
	g.assets++
	added := &fakeAsset{ID: g.assets, Name: r.query.Get("name"), State: "uploaded", contents: r.body}
	release.Assets = append(release.Assets, added)
	return answer(http.StatusCreated, added)
}

// consumer is an addon repository with draft releases, whose origin is a local
// repository behind a GitHub address.
type consumer struct {
	t           *testing.T
	dir, output string
	env         map[string]string
}

func newConsumer(t *testing.T, wbt string, env map[string]string) consumer {
	t.Helper()
	c := consumer{t: t, dir: t.TempDir(), output: filepath.Join(t.TempDir(), "output")}
	origin := t.TempDir()
	ssh := filepath.Join(t.TempDir(), "ssh")
	require.NoError(t, os.WriteFile(ssh, []byte("#!/usr/bin/env bash\ncommand=\"${@: -1}\"\nexec ${command%% *} '"+origin+"'\n"), 0o755))
	c.env = map[string]string{
		"PATH": os.Getenv("PATH"), "HOME": t.TempDir(), "CI": "true", "GITHUB_ACTIONS": "true",
		"GIT_SSH_COMMAND": ssh, "GIT_SSH_VARIANT": "simple", "GIT_CONFIG_GLOBAL": "/dev/null",
		"GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.invalid",
		"GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@example.invalid",
		"GITHUB_OUTPUT": c.output,
	}
	maps.Copy(c.env, env)
	require.NoError(t, os.WriteFile(c.output, nil, 0o644))

	for path, contents := range map[string]string{
		".wbt-release.yaml": "source: commits\nrules: {feat: minor}\nbranches: [main]\ngithub: {draft: true}\n",
		"Addon/.pkgmeta":    "package-as: Addon\n",
		"Addon/Addon.toc":   "## Interface: 120107\n## Title: Addon\n## Version: @project-version@\n\nCore.lua\n",
		"Addon/Core.lua":    "local name = ...\n",
	} {
		path = filepath.Join(c.dir, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(contents), 0o644))
	}
	c.run("git init -q --bare -b main '" + origin + "'")
	c.run("git init -q -b main && mkdir -p .wbt/dist && echo .wbt/ >.git/info/exclude && ln -s '" + wbt + "' .wbt/dist/wow-build-tools")
	c.run("git add -A && git commit -qm 'feat: first' && git remote add origin git@github.com:o/addon.git && git push -q origin main")
	return c
}

func (c consumer) run(script string, env ...string) string {
	c.t.Helper()
	cmd := exec.Command("bash", "-e", "-o", "pipefail", "-c", script)
	cmd.Dir = c.dir
	for name, value := range c.env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	require.NoError(c.t, err, "%s\n%s", script, out)
	return string(out)
}

func (c consumer) draftTag() string {
	c.t.Helper()
	output, err := os.ReadFile(c.output)
	require.NoError(c.t, err)
	require.NoError(c.t, os.Truncate(c.output, 0))
	return strings.TrimSpace(strings.TrimPrefix(string(output), "draft-tag="))
}

func uploads(seen []request) map[string]int {
	count := map[string]int{}
	for _, r := range seen {
		for name, c := range e2eCases() {
			if r.route == c.upload {
				count[name]++
			}
		}
	}
	return count
}

func githubWrites(seen []request) []string {
	var writes []string
	for _, r := range seen {
		if strings.Contains(r.route, "github.com") && !strings.HasPrefix(r.route, "GET ") {
			writes = append(writes, r.route)
		}
	}
	return writes
}

// The release job of ci.yml, then the build that "release: published" starts:
// the draft gets its assets and is published, and each distro gets one upload.
func TestDraftReleaseEndToEnd(t *testing.T) {
	hub := &githubReleases{}
	routes := map[string]reply{}
	for _, c := range e2eCases() {
		routes[c.lookup] = reply{200, recorded(t, c.lookupFixture)}
		routes[c.upload] = c.accepted
	}
	fake := newFakeDistros(t, routes)
	fake.fallback = hub.serve
	c := newConsumer(t, buildWbt(t), fake.env(t))

	steps, _ := releaseSteps(t)
	script := map[string]string{}
	for _, s := range steps {
		script[s.Name] = s.Run
	}
	const build = ".wbt/dist/wow-build-tools build -t ./Addon -r ./.release -p 1853737 -w 27365 -a aN0ajQ6j"

	c.run(script["Run wbt release publish"], "GITHUB_TOKEN=app", "DRY_RUN=false")
	tag := c.draftTag()
	require.Equal(t, "v1.0.0", tag)
	require.Len(t, hub.releases, 1)
	assert.True(t, hub.releases[0].Draft)
	notes := hub.releases[0].Body

	c.run(script["Check out the drafted tag"], "TAG="+tag)
	c.run(build, "GITHUB_OAUTH=job")
	c.run(script["Publish the draft release"], "GITHUB_TOKEN=app", "TAG="+tag)

	require.Len(t, hub.releases, 1)
	published := hub.releases[0]
	assert.False(t, published.Draft)
	assert.Equal(t, notes, published.Body)
	var names []string
	for _, a := range published.Assets {
		names = append(names, a.Name)
	}
	assert.ElementsMatch(t, []string{"release.json", "Addon-v1.0.0.zip"}, names)
	assert.Empty(t, uploads(fake.seen), "the release job uploads to no distro")

	before := len(fake.seen)
	c.run(build, "GITHUB_OAUTH=job", "CF_API_KEY=cf", "WOWI_API_TOKEN=wowi", "WAGO_API_TOKEN=wago",
		"GITHUB_REF=refs/tags/"+tag, "GITHUB_REF_NAME="+tag)

	assert.Equal(t, map[string]int{"curse": 1, "wowi": 1, "wago": 1}, uploads(fake.seen))
	assert.Empty(t, githubWrites(fake.seen[before:]), "the published release is left alone")

	// A later run of the release job finds nothing to finish.
	c.run("git checkout -q main")
	require.NoError(t, os.Truncate(c.output, 0))
	c.run(script["Run wbt release publish"], "GITHUB_TOKEN=app", "DRY_RUN=false")
	assert.Empty(t, c.draftTag())
}
