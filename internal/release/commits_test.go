package release

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestBumpFromMessages(t *testing.T) {
	cases := []struct {
		name string
		msgs []string
		want string
	}{
		{"none", []string{"chore: x", "docs: y", "ci: z", "not conventional"}, ""},
		{"patch fix", []string{"chore: x", "fix(scope): y"}, "patch"},
		{"patch locale", []string{"locale: zhCN"}, "patch"},
		{"patch toc", []string{"toc: bump interface"}, "patch"},
		{"minor wins over patch", []string{"fix: a", "feat(x): b"}, "minor"},
		{"bang is major", []string{"feat: a", "refactor!: b"}, "major"},
		{"breaking footer is major", []string{"fix: a\n\nBREAKING CHANGE: gone"}, "major"},
		{"breaking on non-releasing type", []string{"chore: a\n\nBREAKING CHANGE: gone"}, "major"},
	}
	for _, c := range cases {
		if got := BumpFromMessages(DefaultConfig(), c.msgs); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

// Headers and breaking change notes are read by the commit linter's parser,
// which follows semantic-release.
func TestBumpBreakingNotes(t *testing.T) {
	cases := []struct{ msg, want string }{
		{"fix: a\n\nBREAKING CHANGE: b", "major"},
		{"fix: a\n\nbreaking change: b", "major"},
		{"fix: a\n\nBREAKING CHANGE b", "major"},
		{"fix: a\n\n* BREAKING CHANGE: b", "major"},
		{"fix: a\n\n| BREAKING-CHANGE: b", "major"},
		{"chore: a\nbreaking change: b", "major"},
		{"fix: a\n\nBREAKING CHANGE", "patch"},
		{"fix: a\n\n---------\n\nBREAKING CHANGE: b", "patch"},
		{"BREAKING CHANGE: b", ""},
		{"fix(x): handle (y)!: z", "patch"},
		{"feat(a(b))!: x", "major"},
		{"feat:\tx", ""},
		{"feat:\n\nbody", ""},
	}
	for _, c := range cases {
		if got := BumpFromMessages(DefaultConfig(), []string{c.msg}); got != c.want {
			t.Errorf("%q: got %q want %q", c.msg, got, c.want)
		}
	}
}

// releasercPlugin returns the options of a plugin in the shared .releaserc.json.
func releasercPlugin(t *testing.T, raw []byte, plugin string) json.RawMessage {
	t.Helper()
	var cfg struct {
		Plugins []json.RawMessage `json:"plugins"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	for _, p := range cfg.Plugins {
		var arr []json.RawMessage
		if json.Unmarshal(p, &arr) != nil || len(arr) < 2 {
			continue
		}
		var name string
		_ = json.Unmarshal(arr[0], &name)
		if name == plugin {
			return arr[1]
		}
	}
	t.Fatalf("%s not found in .releaserc.json", plugin)
	return nil
}

func readReleaserc(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "shared.releaserc.json"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The default rules match the .releaserc.json that v1 shared with addons.
func TestReleaseRulesMatchReleaserc(t *testing.T) {
	var opts struct {
		ReleaseRules []struct{ Type, Release string } `json:"releaseRules"`
	}
	if err := json.Unmarshal(releasercPlugin(t, readReleaserc(t), "@semantic-release/commit-analyzer"), &opts); err != nil {
		t.Fatal(err)
	}
	rules := DefaultConfig().Rules
	for _, r := range opts.ReleaseRules {
		if rules[r.Type] != r.Release {
			t.Errorf("type %q: .releaserc.json says %q, DefaultConfig says %q", r.Type, r.Release, rules[r.Type])
		}
	}
}

func TestSectionsAndBranchesMatchReleaserc(t *testing.T) {
	raw := readReleaserc(t)
	var opts struct {
		PresetConfig struct {
			Types []struct{ Type, Section string } `json:"types"`
		} `json:"presetConfig"`
	}
	if err := json.Unmarshal(releasercPlugin(t, raw, "@semantic-release/release-notes-generator"), &opts); err != nil {
		t.Fatal(err)
	}
	var want []Section
	for _, ty := range opts.PresetConfig.Types {
		want = append(want, Section{Type: ty.Type, Heading: ty.Section})
	}
	if got := DefaultConfig().Sections; !reflect.DeepEqual(got, want) {
		t.Errorf("sections: got %v want %v", got, want)
	}
	var cfg struct{ Branches []string }
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if got := DefaultConfig().Branches; !reflect.DeepEqual(got, cfg.Branches) {
		t.Errorf("branches: got %v want %v", got, cfg.Branches)
	}
}

func TestBumpRulesComeFromConfig(t *testing.T) {
	cfg := Config{Rules: map[string]string{"docs": "minor"}}
	if got := BumpFromMessages(cfg, []string{"feat: x", "docs: y"}); got != "minor" {
		t.Errorf("got %q", got)
	}
	if got := BumpFromMessages(cfg, []string{"feat: x"}); got != "" {
		t.Errorf("unlisted type released: %q", got)
	}
	if got := BumpFromMessages(cfg, []string{"feat!: x"}); got != "major" {
		t.Errorf("breaking change: got %q", got)
	}
}

// withoutHashes checks that every entry has a commit hash, then clears it so
// entries can be compared.
func withoutHashes(t *testing.T, entries []Entry) []Entry {
	t.Helper()
	var out []Entry
	for _, e := range entries {
		if len(e.Hash) < 40 {
			t.Errorf("%q: bad hash %q", e.Description, e.Hash)
		}
		e.Hash = ""
		out = append(out, e)
	}
	return out
}

func TestCommitStrategyPlan(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "init")
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	s := CommitStrategy{Config: DefaultConfig()}
	if p, err := s.Plan(dir, "main"); err != nil || p.Bump != "" || len(p.Entries) != 0 {
		t.Errorf("empty range: %+v, %v", p, err)
	}
	for _, msg := range []string{
		"chore: tidy",
		"not conventional",
		"fix(ui): bug\n\nlonger body",
		"drop old API\n\nBREAKING CHANGE: gone",
		"feat!: thing",
	} {
		gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", msg)
	}
	p, err := s.Plan(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if p.Bump != "major" {
		t.Errorf("bump = %q", p.Bump)
	}
	got := withoutHashes(t, p.Entries)
	// Newest first, as git log lists them.
	want := []Entry{
		{Type: "feat", Description: "thing", Breaking: true, Message: "feat!: thing"},
		{Description: "drop old API", Breaking: true, Message: "drop old API\n\nBREAKING CHANGE: gone"},
		{Type: "fix", Scope: "ui", Description: "bug", Message: "fix(ui): bug\n\nlonger body"},
		{Type: "chore", Description: "tidy", Message: "chore: tidy"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("entries:\ngot  %+v\nwant %+v", got, want)
	}
	if _, err := s.Plan(dir, "no-such-ref"); err == nil {
		t.Error("expected error for unknown base ref")
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestAutoBumpFromGitCommits(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "feat: already on main")
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	if _, err := AutoBump(DefaultConfig(), dir, "main"); err == nil {
		t.Error("expected error when the branch has no commits")
	}
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "chore: tidy")
	if _, err := AutoBump(DefaultConfig(), dir, "main"); err == nil {
		t.Error("expected error when no commit triggers a release")
	}
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "fix: bug")
	if got, err := AutoBump(DefaultConfig(), dir, "main"); err != nil || got != "patch" {
		t.Errorf("got %q, %v", got, err)
	}
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "feat: thing")
	if got, _ := AutoBump(DefaultConfig(), dir, "main"); got != "minor" {
		t.Errorf("got %q", got)
	}
	// The feat already on main must not count.
	gitIn(t, dir, "checkout", "-q", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "feat!: breaking, on main only")
	gitIn(t, dir, "checkout", "-q", "pr")
	if got, _ := AutoBump(DefaultConfig(), dir, "main"); got != "minor" {
		t.Errorf("main-only commits leaked in: %q", got)
	}
}

func TestAutoBumpNoReleaseIsSentinel(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "init")
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "chore: x")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "not conventional")
	_, err := AutoBump(DefaultConfig(), dir, "main")
	if !errors.Is(err, ErrNoRelease) {
		t.Fatalf("got %v", err)
	}
	want := "no release-triggering commits between main and HEAD (2 commits); pass --bump explicitly"
	if err.Error() != want {
		t.Errorf("got %q want %q", err, want)
	}
}
