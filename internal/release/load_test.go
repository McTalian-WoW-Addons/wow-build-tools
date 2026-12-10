package release

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/commitlint"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

func writeConfig(t *testing.T, dir, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(content), 0o600))
}

func subDir(t *testing.T, dir string) string {
	t.Helper()
	sub := filepath.Join(dir, "Addon", "locale")
	require.NoError(t, os.MkdirAll(sub, 0o755))
	return sub
}

func TestLoadConfigWithoutFileIsTheDefault(t *testing.T) {
	g := newTestGit(t)
	outside := t.TempDir()
	// Only the file at the top of a repository counts.
	writeConfig(t, outside, "nonsense")
	sub := subDir(t, g.dir)
	writeConfig(t, sub, "nonsense")

	for _, dir := range []string{g.dir, sub, outside, filepath.Join(g.dir, "missing"), ""} {
		if dir == "" {
			t.Chdir(g.dir)
		}
		cfg, err := LoadConfig(dir)
		require.NoError(t, err, dir)
		assert.Equal(t, DefaultConfig(), cfg, dir)
	}
}

func TestLoadConfigReadsTheTopLevelFile(t *testing.T) {
	g := newTestGit(t)
	writeConfig(t, g.dir, "source: commits\nrules: {docs: patch}\ntypes: [docs, deps]\n")
	sub := subDir(t, g.dir)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(sub, link))
	want := Config{
		Source: SourceCommits,
		Preset: PresetConventionalCommits,
		Rules:  map[string]string{"docs": "patch"},
		Types:  []string{"docs", "deps"},
	}

	for _, dir := range []string{g.dir, sub, link} {
		cfg, err := LoadConfig(dir)
		require.NoError(t, err)
		assert.Equal(t, want, cfg)
	}
}

func TestLoadConfigDefaultsTypes(t *testing.T) {
	cfg, err := parseConfig([]byte("source: commits\nrules: {}\n"))
	require.NoError(t, err)
	assert.Equal(t, commitlint.DefaultTypes(), cfg.Types)
}

func TestLoadConfigErrors(t *testing.T) {
	const ok = "source: commits\nrules: {}\n"
	cases := []struct{ name, content, want string }{
		{"empty", "", "the file is empty"},
		{"only comments", "# nothing\n", "the file is empty"},
		{"unknown key", ok + "brunches: [main]\n", "field brunches not found"},
		{"unknown nested key", ok + "git: {asset: [a]}\n", "field asset not found"},
		{"unknown section key", ok + "sections: [{type: a, title: b}]\n", "field title not found"},
		{"repeated key", ok + "source: commits\n", `"source" already defined`},
		{"second document", ok + "---\nsource: commits\n", "only one YAML document"},
		{"wrong shape", ok + "types: feat\n", "cannot construct"},
		{"no source", "rules: {}\n", `source: "" is not supported`},
		{"unknown source", "source: changesets\nrules: {}\n", `source: "changesets" is not supported`},
		{"unknown preset", ok + "preset: angular\n", `preset: "angular" is not supported`},
		{"no rules", "source: commits\n", "rules: required"},
		{"unknown bump", "source: commits\nrules: {fix: patch, feat: Minor}\n", `rules.feat: "Minor" is not major, minor or patch`},
		{"empty bump", "source: commits\nrules: {feat: }\n", `rules.feat: ""`},
		{"false bump", "source: commits\nrules: {feat: false}\n", `rules.feat: "false"`},
		{"rule outside the default types", "source: commits\nrules: {deps: patch}\n", "rules.deps: type is not in types"},
		{"rule outside the listed types", "source: commits\nrules: {docs: patch, feat: minor}\ntypes: [feat]\n", "rules.docs: type is not in types"},
	}
	for _, c := range cases {
		g := newTestGit(t)
		writeConfig(t, g.dir, c.content)
		_, err := LoadConfig(g.dir)
		require.Error(t, err, c.name)
		assert.Contains(t, err.Error(), c.want, c.name)
		assert.Contains(t, err.Error(), ConfigFileName, c.name)
	}
}

func TestLoadConfigUnreadableFileIsAnError(t *testing.T) {
	g := newTestGit(t)
	require.NoError(t, os.Symlink("nowhere", filepath.Join(g.dir, ConfigFileName)))
	_, err := LoadConfig(g.dir)
	assert.ErrorContains(t, err, "reading release config")
}

// What "release migrate" prints loads back as the same config.
func TestLoadConfigRoundTrip(t *testing.T) {
	minimalConfig, _ := mustParse(t, minimal(notesPlugin))
	own, _, err := ReadReleaserc(filepath.Join("testdata", "own.releaserc"))
	require.NoError(t, err)
	assets := DefaultConfig()
	assets.GitHub.Assets = []Asset{{Path: "a.zip", Name: "n", Label: "l"}}

	for _, want := range []Config{DefaultConfig(), own, assets, minimalConfig} {
		data, err := yaml.Marshal(want)
		require.NoError(t, err)
		got, err := parseConfig(data)
		require.NoError(t, err, string(data))
		// An empty list reads back as empty rather than nil.
		again, err := yaml.Marshal(got)
		require.NoError(t, err)
		assert.Equal(t, string(data), string(again))
		assert.Equal(t, want.GitHub, got.GitHub)
		assert.Equal(t, want.Rules, got.Rules)
	}
}

func TestDefaultConfigIsValid(t *testing.T) {
	assert.NoError(t, DefaultConfig().validate())
}

// A migrated rule for a type of the repository's own still gives a file that
// loads.
func TestReleasercAllowsTypesWithRules(t *testing.T) {
	cfg, findings := mustParse(t, minimal(`["@semantic-release/commit-analyzer",{"releaseRules":[`+
		`{"type":"deps","release":"patch"},{"type":"wip","release":false}]}],`+notesPlugin))

	assert.Equal(t, append(commitlint.DefaultTypes(), "deps"), cfg.Types)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Reason, `"deps" has a release rule, so it is added to types`)
	data, err := yaml.Marshal(cfg)
	require.NoError(t, err)
	_, err = parseConfig(data)
	assert.NoError(t, err)
}

// This repository's .wbt-release.yaml is what migrating its v1 .releaserc gave,
// plus draft releases.
func TestOwnReleaseConfigMatchesReleaserc(t *testing.T) {
	want, _, err := ReadReleaserc(filepath.Join("testdata", "own.releaserc"))
	require.NoError(t, err)
	want.GitHub.Draft = true
	got, err := LoadConfig(".")
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestReleasercReportsRevertRules(t *testing.T) {
	for _, release := range []string{`"patch"`, `"major"`, `false`} {
		cfg, findings := mustParse(t, minimal(`["@semantic-release/commit-analyzer",{"releaseRules":[`+
			`{"type":"revert","release":`+release+`}]}],`+notesPlugin))
		assert.Equal(t, []string{pluginAnalyzer + ".releaseRules[0]"}, settings(findings), release)
		assert.Contains(t, findings[0].Reason, `ignores the "revert" type`)
		assert.NotContains(t, cfg.Rules, "revert")
	}
}

// "locale resolve --bump auto" drops a commit and its revert, as "release next"
// does, when both are in the range.
func TestAutoBumpDropsRevertedPairs(t *testing.T) {
	g := newTestGit(t)
	g.commit("chore: start")
	g.run("tag", "v1.0.0")
	g.commit("feat: shiny")
	hash, err := gitOutput(g.dir, "rev-parse", "HEAD")
	require.NoError(t, err)
	g.commit("revert: feat: shiny\n\nThis reverts commit " + hash[:40] + ".")

	_, err = AutoBump(DefaultConfig(), g.dir, "v1.0.0")
	assert.ErrorIs(t, err, ErrNoRelease)
	assert.ErrorContains(t, err, "(2 commits)")

	g.commit("fix: other")
	bump, err := AutoBump(DefaultConfig(), g.dir, "v1.0.0")
	require.NoError(t, err)
	assert.Equal(t, "patch", bump)
}
