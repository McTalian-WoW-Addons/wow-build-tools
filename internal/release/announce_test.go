package release

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/github"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeItem struct {
	pr, merged       bool
	labels, comments []string
}

// fakeIssues serves the commit, issue and label endpoints.
type fakeIssues struct {
	// pulls maps a commit to its pull requests.
	pulls  map[string][]github.PullRequest
	items  map[int]*fakeItem
	labels []string
	// broken fails every request whose method and path contain it.
	broken string
	writes int
}

func (f *fakeIssues) serveIssues(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/repos/o/r/")
	if f.broken != "" && strings.Contains(r.Method+" "+path, f.broken) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("{\n\"message\": \"Resource not accessible by integration\"\n}"))
		return
	}
	if r.Method == http.MethodPost {
		f.writes++
	}
	parts := strings.Split(path, "/")
	switch parts[0] {
	case "commits":
		pulls := f.pulls[parts[1]]
		// The label of a pull request changes after its commit was recorded.
		for i := range pulls {
			if item := f.items[pulls[i].Number]; item != nil {
				pulls[i].Labels = toLabels(item.labels)
			}
		}
		_ = json.NewEncoder(w).Encode(append([]github.PullRequest{}, pulls...))
	case "labels":
		f.serveLabels(w, r, parts)
	case "issues":
		f.serveIssue(w, r, parts)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func toLabels(names []string) []github.Label {
	labels := []github.Label{}
	for _, n := range names {
		labels = append(labels, github.Label{Name: n})
	}
	return labels
}

func (f *fakeIssues) serveLabels(w http.ResponseWriter, r *http.Request, parts []string) {
	if r.Method == http.MethodPost {
		var label github.Label
		_ = json.NewDecoder(r.Body).Decode(&label)
		f.labels = append(f.labels, label.Name)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("{}"))
		return
	}
	if !slices.Contains(f.labels, parts[1]) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_, _ = w.Write([]byte("{}"))
}

func (f *fakeIssues) serveIssue(w http.ResponseWriter, r *http.Request, parts []string) {
	number, _ := strconv.Atoi(parts[1])
	item := f.items[number]
	switch {
	case item == nil:
		w.WriteHeader(http.StatusNotFound)
	case len(parts) == 2:
		issue := map[string]any{"number": number, "state": "closed", "labels": toLabels(item.labels)}
		if item.pr {
			merged := map[string]any{}
			if item.merged {
				merged["merged_at"] = "2026-05-01T00:00:00Z"
			}
			issue["pull_request"] = merged
		}
		_ = json.NewEncoder(w).Encode(issue)
	case parts[2] == "comments" && r.Method == http.MethodPost:
		var c github.Comment
		_ = json.NewDecoder(r.Body).Decode(&c)
		item.comments = append(item.comments, c.Body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("{}"))
	case parts[2] == "comments":
		comments := []github.Comment{}
		for _, body := range item.comments {
			comments = append(comments, github.Comment{Body: body})
		}
		_ = json.NewEncoder(w).Encode(comments)
	default:
		var payload struct{ Labels []string }
		_ = json.NewDecoder(r.Body).Decode(&payload)
		item.labels = append(item.labels, payload.Labels...)
		_, _ = w.Write([]byte("[]"))
	}
}

func pull(number int, repo, mergedAt, body string) github.PullRequest {
	pr := github.PullRequest{Number: number, Body: body, MergedAt: mergedAt}
	pr.Base.Repo.FullName = repo
	return pr
}

// newAnnounceRepo adds to v1.1.0 the commit of PR 10, which closes issue 3 in
// its body and issue 4 in the commit message.
func newAnnounceRepo(t *testing.T) publishRepo {
	t.Helper()
	r := newPublishRepo(t)
	sha := r.commit("fix: broken (#10)\n\nFixes #4, #99 and #11\nPart of #5")
	r.run("push", "-q", "origin", "main")
	r.gh.pulls = map[string][]github.PullRequest{sha: {
		pull(10, "O/R", "2026-05-01T00:00:00Z", "Closes: #3\n<!-- closes #5 -->\n```\ncloses #5\n```\nSee `closes #5`; closes other/repo#5"),
		pull(12, "o/r", "", "closes #5"),
		pull(13, "fork/r", "2026-05-01T00:00:00Z", "closes #5"),
	}}
	r.gh.items = map[int]*fakeItem{
		3: {}, 4: {labels: []string{"Released"}}, 5: {}, 10: {pr: true, merged: true},
		11: {pr: true}, 12: {pr: true}, 13: {pr: true},
	}
	return r
}

// assertAnnounced checks that exactly PR 10 and issues 3 and 4 have one comment
// and the label.
func (r publishRepo) assertAnnounced() {
	r.t.Helper()
	for number, item := range r.gh.items {
		if !slices.Contains([]int{3, 4, 10}, number) {
			assert.Empty(r.t, item.comments, number)
			assert.Empty(r.t, item.labels, number)
			continue
		}
		require.Len(r.t, item.comments, 1, number)
		require.Len(r.t, item.labels, 1, number)
		assert.True(r.t, strings.EqualFold("released", item.labels[0]), number)
	}
	assert.Equal(r.t, []string{"released"}, r.gh.labels)
}

func TestPublishAnnounces(t *testing.T) {
	r := newAnnounceRepo(t)
	r.write("dist/bin", "two")

	out := r.mustPublish(withAssets())

	r.assertAnnounced()
	assert.Equal(t, ":tada: This PR is included in version 1.1.0 :tada:\n\n"+
		"The release is available on [GitHub release](https://github.com/o/r/releases/tag/v1.1.0)\n\n"+
		"<!-- wbt:released v1.1.0 -->", r.gh.items[10].comments[0])
	assert.Contains(t, r.gh.items[3].comments[0], "This issue has been resolved in version 1.1.0")
	assert.Contains(t, out, "#99 is referenced but does not exist")
	assert.Contains(t, out, "PR #11 is referenced but not merged")
	assert.NotContains(t, out, "warning")

	// A re-run of the old run finds the release complete.
	writes := r.gh.writes
	r.mustPublish(withAssets())
	assert.Equal(t, writes, r.gh.writes)
}

func TestPublishAnnounceAgainAddsNothing(t *testing.T) {
	r := newAnnounceRepo(t)
	r.mustPublish(DefaultConfig())
	writes := r.gh.writes
	// The release is gone, so the next run makes it, and announces it, again.
	r.gh.releases = r.gh.releases[:1]

	out := r.mustPublish(DefaultConfig())

	assert.Contains(t, out, "PR #10 already has the comment on v1.1.0")
	assert.Equal(t, writes, r.gh.writes)
	r.assertAnnounced()
}

func TestPublishAnnounceDryRun(t *testing.T) {
	r := newAnnounceRepo(t)

	out, err := r.publish(DefaultConfig(), true)

	require.NoError(t, err, out)
	assert.Zero(t, r.gh.writes)
	for _, want := range []string{`would create the label "released"`, "would comment on PR #10", "would label PR #10: released",
		"would comment on issue #3", "would comment on issue #4"} {
		assert.Contains(t, out, want)
	}
	assert.NotContains(t, out, "would label issue #4")
}

func TestPublishAnnounceFailureOnlyWarns(t *testing.T) {
	for broken, want := range map[string]string{
		"GET commits/":            "pull requests of commit",
		"GET issues/3":            "#3 is not updated",
		"GET issues/10/comments":  "no comment on PR #10: reading",
		"POST issues/10/comments": "no comment on PR #10",
		"POST issues/10/labels":   "PR #10 is not labelled released",
		"POST labels":             `label "released" is not created`,
	} {
		r := newAnnounceRepo(t)
		r.gh.broken = broken

		out, err := r.publishInActions(DefaultConfig(), false)

		require.NoError(t, err, broken)
		assert.Contains(t, out, "::warning::"+want, broken)
		assert.Contains(t, out, "%0A", broken)
		assert.Contains(t, out, "release v1.1.0 is complete", broken)
	}
	r := newAnnounceRepo(t)
	r.gh.broken = "POST issues/10/comments"
	assert.Contains(t, r.mustPublish(DefaultConfig()), "warning: no comment on PR #10")
}

func TestPublishAnnounceSettings(t *testing.T) {
	publish := func(gh GitHubConfig) publishRepo {
		r := newAnnounceRepo(t)
		cfg := DefaultConfig()
		cfg.GitHub = &gh
		r.mustPublish(cfg)
		return r
	}
	off := &SuccessComment{Disabled: true}

	r := publish(GitHubConfig{SuccessComment: off, ReleasedLabels: &[]string{}})
	assert.Zero(t, r.gh.writes)

	r = publish(GitHubConfig{SuccessComment: off})
	assert.Empty(t, r.gh.items[10].comments)
	assert.Equal(t, []string{"released"}, r.gh.items[10].labels)

	r = publish(GitHubConfig{
		SuccessComment: &SuccessComment{Template: "#${issue.number} shipped in ${nextRelease.gitTag} after ${lastRelease.gitTag}"},
		ReleasedLabels: &[]string{},
	})
	assert.Equal(t, []string{"#3 shipped in v1.1.0 after v1.0.0\n\n<!-- wbt:released v1.1.0 -->"}, r.gh.items[3].comments)
	assert.Empty(t, r.gh.items[3].labels)
}

func TestClosingReferences(t *testing.T) {
	for text, want := range map[string]string{
		"closes #1":                                "1",
		"Closes #1, #2 and #3":                     "1 2 3",
		"Resolved: #1. Fixes #2":                   "1 2",
		"fix: handle #1":                           "",
		"fix a crash first seen in #1":             "",
		"closes #1, see also #2":                   "1",
		"prefixes #1":                              "",
		"Part of #1":                               "",
		"feat: x\n\nBREAKING CHANGE: y\nCloses #1": "1",
		"```\ncloses #1":                           "",
		"~~~\ncloses #1\n~~~\ncloses #2":           "2",
	} {
		var got []string
		for _, r := range closingReferences(text) {
			got = append(got, r.issue)
		}
		assert.Equal(t, want, strings.Join(got, " "), fmt.Sprintf("%q", text))
	}
}

func TestSuccessCommentConfig(t *testing.T) {
	load := func(github string) (Config, error) {
		return parseConfig([]byte("source: commits\nrules: {}\ngithub: " + github + "\n"))
	}
	cfg, err := load("{}")
	require.NoError(t, err)
	assert.True(t, cfg.GitHub.commentsOn())
	assert.Equal(t, []string{"released"}, cfg.GitHub.releasedLabels())

	cfg, err = load("{successComment: false, releasedLabels: []}")
	require.NoError(t, err)
	assert.False(t, cfg.GitHub.commentsOn())
	assert.Empty(t, cfg.GitHub.releasedLabels())

	cfg, err = load(`{successComment: "v${nextRelease.version}", releasedLabels: [a, b]}`)
	require.NoError(t, err)
	assert.Equal(t, "v${nextRelease.version}", cfg.GitHub.SuccessComment.Template)

	for settings, want := range map[string]string{
		"{successComment: 3}":                "want true, false or a template",
		"{successComment: {a: b}}":           "want true, false or a template",
		`{successComment: ""}`:               "the template is empty",
		`{successComment: "${issue.title}"}`: "unsupported placeholder",
		`{successComment: "<%= x %>"}`:       "only ${...}",
		`{releasedLabels: [""]}`:             "a label is empty",
		`{releasedLabels: ["${branch}"]}`:    "templates are not supported",
		`{releasedLabels: false}`:            "cannot construct",
		`{successComments: false}`:           "not found",
	} {
		_, err := load(settings)
		assert.ErrorContains(t, err, want, settings)
	}
}

func TestMigrateAnnouncements(t *testing.T) {
	off := &SuccessComment{Disabled: true}
	none := &[]string{}
	for options, want := range map[string]struct {
		comment  *SuccessComment
		labels   *[]string
		findings []string
	}{
		`{}`: {},
		`{"successComment":null,"releasedLabels":null}`:          {},
		`{"successComment":""}`:                                  {},
		`{"successComment":false}`:                               {off, none, []string{"successComment"}},
		`{"successCommentCondition":false,"successComment":"x"}`: {off, none, []string{"successCommentCondition"}},
		`{"successCommentCondition":"<% x %>"}`:                  {findings: []string{"successCommentCondition"}},
		`{"successComment":"v${nextRelease.version}"}`:           {comment: &SuccessComment{Template: "v${nextRelease.version}"}},
		`{"successComment":"${issue.pull_request ? 'a' : 'b'}"}`: {findings: []string{"successComment"}},
		`{"releasedLabels":false}`:                               {labels: none},
		`{"releasedLabels":"shipped"}`:                           {labels: &[]string{"shipped"}},
		`{"releasedLabels":["released<%= nextRelease.channel ? ` + "` on @${nextRelease.channel}`" + ` : \"\" %>"]}`: {},
		`{"releasedLabels":["a","on ${branch.name}"]}`:                                                               {labels: &[]string{"a"}, findings: []string{"releasedLabels[1]"}},
	} {
		cfg, findings := mustParse(t, minimal(notesPlugin+`,["`+pluginGitHub+`",`+options+`]`))
		assert.Equal(t, want.comment, cfg.GitHub.SuccessComment, options)
		assert.Equal(t, want.labels, cfg.GitHub.ReleasedLabels, options)
		var got []string
		for _, f := range findings {
			got = append(got, strings.TrimPrefix(f.Setting, pluginGitHub+"."))
		}
		assert.Equal(t, want.findings, got, options)
	}
	for _, options := range []string{`{"successComment":3}`, `{"releasedLabels":[3]}`} {
		_, _, err := parseReleaserc([]byte(minimal(notesPlugin + `,["` + pluginGitHub + `",` + options + `]`)))
		assert.Error(t, err, options)
	}
}
