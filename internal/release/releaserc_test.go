package release

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/commitlint"
)

func settings(findings []Finding) []string {
	var out []string
	for _, f := range findings {
		out = append(out, f.Setting)
	}
	return out
}

func mustParse(t *testing.T, raw string) (Config, []Finding) {
	t.Helper()
	cfg, findings, err := parseReleaserc([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return cfg, findings
}

// minimal wraps plugin entries in an otherwise fully supported configuration.
func minimal(plugins string) string {
	return `{"branches":["main"],"preset":"conventionalcommits","plugins":[` + plugins + `]}`
}

const notesPlugin = `"@semantic-release/release-notes-generator"`

func TestMigrateSharedAddonReleaserc(t *testing.T) {
	cfg, findings, err := ReadReleaserc(filepath.Join("testdata", "shared.releaserc.json"))
	if err != nil {
		t.Fatal(err)
	}
	if want := DefaultConfig(); !reflect.DeepEqual(cfg, want) {
		t.Errorf("config:\ngot  %+v\nwant %+v", cfg, want)
	}
	// Only the maintenance branch pattern.
	want := []string{"branches[0]"}
	if got := settings(findings); !reflect.DeepEqual(got, want) {
		t.Errorf("findings: %v", findings)
	}
}

func TestMigrateOwnReleaserc(t *testing.T) {
	cfg, findings, err := ReadReleaserc(filepath.Join("testdata", "own.releaserc"))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Source: SourceCommits,
		Preset: PresetConventionalCommits,
		Rules:  map[string]string{"feat": "minor", "fix": "patch", "perf": "patch"},
		Sections: []Section{
			{Type: "feat", Heading: "✨ Features"},
			{Type: "fix", Heading: "🪲 Bug Fixes"},
			{Type: "perf", Heading: "⚡ Performance"},
		},
		Branches: []string{"main"},
		Git: &GitConfig{
			Assets:  []string{"dist/wow-build-tools"},
			Message: "chore(release): ${nextRelease.version} [skip ci]",
		},
		GitHub: &GitHubConfig{},
		Types:  commitlint.DefaultTypes(),
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("config:\ngot  %+v\nwant %+v", cfg, want)
	}
	if len(findings) != 0 {
		t.Errorf("findings: %v", findings)
	}
}

func TestRevertTypeDoesNotRelease(t *testing.T) {
	own, _, err := ReadReleaserc(filepath.Join("testdata", "own.releaserc"))
	if err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []Config{DefaultConfig(), own} {
		if got := BumpFromMessages(cfg, []string{"revert: x"}); got != "" {
			t.Errorf("revert released %q under %v", got, cfg.Rules)
		}
	}
}

// Unlike semantic-release, a custom rule never lowers a breaking change, so
// there is nothing to report about it.
func TestBreakingChangesStayMajorUnderCustomRules(t *testing.T) {
	cfg, findings := mustParse(t, minimal(`["@semantic-release/commit-analyzer",{"releaseRules":[`+
		`{"type":"locale","release":"patch"},{"type":"toc","release":false}]}],`+notesPlugin))
	if len(findings) != 0 {
		t.Errorf("findings: %v", findings)
	}
	for _, msg := range []string{"locale!: x", "toc!: x", "locale: x\n\nBREAKING CHANGE: y"} {
		if got := BumpFromMessages(cfg, []string{msg}); got != "major" {
			t.Errorf("%q: got %q", msg, got)
		}
	}
}

func TestReleasercDefaults(t *testing.T) {
	cfg, findings := mustParse(t, `{}`)
	if want := []string{"+([0-9])?(.{+([0-9]),x}).x", "master", "main", "next", "next-major"}; !reflect.DeepEqual(cfg.Branches, want) {
		t.Errorf("branches: %v", cfg.Branches)
	}
	if cfg.GitHub == nil || cfg.Git != nil || len(cfg.Sections) != 5 {
		t.Errorf("config: %+v", cfg)
	}
	got := strings.Join(settings(findings), " ")
	for _, s := range []string{"branches[5]", "branches[6]", "plugins[2]", pluginAnalyzer + ".preset", pluginNotes + ".preset"} {
		if !strings.Contains(got, s) {
			t.Errorf("no finding for %s in %v", s, findings)
		}
	}
}

func TestReleasercRules(t *testing.T) {
	analyzer := `["@semantic-release/commit-analyzer",{"releaseRules":[
		{"type":"docs","release":"patch"},{"type":"docs","release":"minor"},{"type":"docs","release":false},
		{"type":"perf","release":false},{"type":"fix","release":null},{"type":"feat","release":"major"},
		{"type":"chore","scope":"deps","release":"patch"},{"breaking":true,"release":"major"},
		{"type":"{a,b}","release":"patch"},{"type":"ci","release":"premajor"},{"type":"ci"}]}],`
	cfg, findings := mustParse(t, minimal(analyzer+notesPlugin))
	want := map[string]string{"docs": "minor", "feat": "major"}
	if !reflect.DeepEqual(cfg.Rules, want) {
		t.Errorf("rules: %v", cfg.Rules)
	}
	var out []string
	for _, f := range findings {
		out = append(out, f.String())
	}
	got := strings.Join(out, "\n")
	for _, s := range []string{
		"releaseRules[6]: rule left out: matching on scope",
		"releaseRules[7]: rule left out: only rules that match on a type",
		`releaseRules[8]: rule left out: glob type "{a,b}"`,
		`releaseRules[9]: rule left out: release "premajor"`,
		"releaseRules[10]: rule left out: release (missing)",
	} {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in:\n%s", s, got)
		}
	}
	if len(findings) != 5 {
		t.Errorf("want 5 findings, got:\n%s", got)
	}
}

func TestReleasercFindings(t *testing.T) {
	const a, n = pluginAnalyzer, pluginNotes
	const g, gh = pluginGit, pluginGitHub
	cases := []struct {
		name, raw string
		want      []string
	}{
		{"unknown and inline plugins", minimal(notesPlugin + `,"@semantic-release/exec",["@semantic-release/changelog",{}],{"verifyConditions":"x"},` + notesPlugin),
			[]string{"plugins[1]", "plugins[2]", "plugins[3]", "plugins[4]"}},
		{"top-level options", `{"branches":"main","preset":"conventionalcommits","plugins":[` + notesPlugin + `],"tagFormat":"v${version}","extends":"x","ci":null}`,
			[]string{"extends", "tagFormat"}},
		{"presets", minimal(`["` + a + `",{"preset":"angular"}],["` + n + `",{"preset":"eslint"}]`),
			[]string{a + ".preset", n + ".preset"}},
		{"analyzer options", minimal(`["` + a + `",{"parserOpts":{},"presetConfig":{},"releaseRules":"./rules.js"}],` + notesPlugin),
			[]string{a + ".presetConfig", a + ".releaseRules", a + ".parserOpts"}},
		{"notes options", minimal(`["` + n + `",{"writerOpts":{},"presetConfig":{"issuePrefixes":["#"],"types":[{"type":"a","section":"A","scope":"s"},{"type":"b"}]}}]`),
			[]string{n + ".presetConfig.types[0]", n + ".presetConfig.types[1]", n + ".presetConfig.issuePrefixes", n + ".writerOpts"}},
		{"no notes generator", `{"branches":["main"],"preset":"conventionalcommits","presetConfig":{},"plugins":[]}`,
			[]string{n, "presetConfig"}},
		{"git options", minimal(notesPlugin + `,["` + g + `",{"assets":["a",["b","!c"],{"label":"l"},{"path":"d","label":"l"}],"other":1}]`),
			[]string{g + ".assets[1]", g + ".assets[2]", g + ".assets[3]", g + ".other"}},
		{"github options", minimal(notesPlugin + `,["` + gh + `",{"assets":[{"path":"a","extra":1},{"path":2},3],"draftRelease":true}]`),
			[]string{gh + ".assets[0].extra", gh + ".assets[1]", gh + ".assets[2]", gh + ".draftRelease"}},
		{"branch objects", `{"branches":[{"name":"main"},{"name":"beta","prerelease":true},{}],"preset":"conventionalcommits","plugins":[` + notesPlugin + `]}`,
			[]string{"branches[1]", "branches[2]"}},
	}
	for _, c := range cases {
		_, findings := mustParse(t, c.raw)
		if got := settings(findings); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v want %v\n%v", c.name, got, c.want, findings)
		}
	}
}

func TestReleasercPluginForms(t *testing.T) {
	cfg, findings := mustParse(t, `{"branches":["main"],"preset":"conventionalcommits",
		"presetConfig":{"types":[{"type":"fix","hidden":true},{"type":"fix","section":"Later"},{"type":"feat","section":"New"}]},
		"releaseRules":[{"type":"toc","release":"patch"}],
		"plugins":[["@semantic-release/commit-analyzer",null],["@semantic-release/release-notes-generator"],
			{"path":"@semantic-release/git","assets":"a.txt","message":"m"},
			["@semantic-release/github",{"assets":["x",{"path":"y","name":"n","label":"l"}]}]]}`)
	if cfg.Rules["toc"] != "patch" {
		t.Errorf("top-level releaseRules not inherited: %v", cfg.Rules)
	}
	if want := []Section{{Type: "feat", Heading: "New"}}; !reflect.DeepEqual(cfg.Sections, want) {
		t.Errorf("sections: %v", cfg.Sections)
	}
	if want := (&GitConfig{Assets: []string{"a.txt"}, Message: "m"}); !reflect.DeepEqual(cfg.Git, want) {
		t.Errorf("git: %+v", cfg.Git)
	}
	if want := []Asset{{Path: "x"}, {Path: "y", Name: "n", Label: "l"}}; !reflect.DeepEqual(cfg.GitHub.Assets, want) {
		t.Errorf("github: %+v", cfg.GitHub)
	}
	if len(findings) != 0 {
		t.Errorf("findings: %v", findings)
	}
}

func TestReleasercGitAssetDefaults(t *testing.T) {
	cfg, _ := mustParse(t, minimal(`"@semantic-release/git"`))
	if !reflect.DeepEqual(cfg.Git.Assets, defaultGitAssets) || cfg.Git.Message != defaultGitMessage {
		t.Errorf("git: %+v", cfg.Git)
	}
	cfg, _ = mustParse(t, minimal(`["@semantic-release/git",{"assets":false}]`))
	if len(cfg.Git.Assets) != 0 {
		t.Errorf("assets: %v", cfg.Git.Assets)
	}
}

func TestReleasercInvalid(t *testing.T) {
	for _, raw := range []string{
		"branches:\n  - main\n",
		`{"branches":[1]}`,
		`{"branches":[{"name":1}]}`,
		`{"plugins":[[]]}`,
		`{"plugins":[[1]]}`,
		`{"plugins":[["x",1]]}`,
		`{"preset":1}`,
		minimal(`["@semantic-release/release-notes-generator",{"presetConfig":1}]`),
		minimal(`["@semantic-release/release-notes-generator",{"presetConfig":{"types":1}}]`),
		minimal(`["@semantic-release/release-notes-generator",{"presetConfig":{"types":[{"type":1}]}}]`),
		minimal(`["@semantic-release/git",{"message":1}]`),
	} {
		if _, _, err := parseReleaserc([]byte(raw)); err == nil {
			t.Errorf("%s: expected an error", raw)
		}
	}
	if _, _, err := ReadReleaserc(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("expected an error for a missing file")
	}
}

func TestFindReleaserc(t *testing.T) {
	cases := []struct {
		name    string
		files   map[string]string
		want    string
		ignored []string
		wantErr string
	}{
		{name: "nothing", wantErr: "no semantic-release configuration"},
		{name: "json", files: map[string]string{".releaserc.json": "{}", "package.json": `{"name":"x"}`}, want: ".releaserc.json"},
		{name: "precedence", files: map[string]string{".releaserc": "{}", ".releaserc.json": "{}", "release.config.js": ""},
			want: ".releaserc", ignored: []string{".releaserc.json", "release.config.js"}},
		{name: "yaml", files: map[string]string{".releaserc.yaml": ""}, wantErr: "reads .releaserc.yaml"},
		{name: "package.json wins", files: map[string]string{".releaserc": "{}", "package.json": `{"release":{}}`}, wantErr: "reads package.json"},
		{name: "bad package.json", files: map[string]string{"package.json": "nope"}, wantErr: "parsing package.json"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		for name, content := range c.files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		path, findings, err := FindReleaserc(dir)
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: error %v", c.name, err)
			}
			continue
		}
		if err != nil || path != filepath.Join(dir, c.want) || !reflect.DeepEqual(settings(findings), c.ignored) {
			t.Errorf("%s: %q %v %v", c.name, path, findings, err)
		}
	}
}
