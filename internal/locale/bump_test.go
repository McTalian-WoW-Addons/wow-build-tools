package locale

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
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
		if got := BumpFromMessages(c.msgs); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

// The custom release rules must stay in step with .releaserc.json.
func TestReleaseRulesMatchReleaserc(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".releaserc.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Plugins []json.RawMessage `json:"plugins"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range cfg.Plugins {
		var arr []json.RawMessage
		if json.Unmarshal(p, &arr) != nil || len(arr) < 2 {
			continue
		}
		var name string
		_ = json.Unmarshal(arr[0], &name)
		if name != "@semantic-release/commit-analyzer" {
			continue
		}
		found = true
		var opts struct {
			ReleaseRules []struct{ Type, Release string } `json:"releaseRules"`
		}
		if err := json.Unmarshal(arr[1], &opts); err != nil {
			t.Fatal(err)
		}
		for _, r := range opts.ReleaseRules {
			if releaseRules[r.Type] != r.Release {
				t.Errorf("type %q: .releaserc.json says %q, releaseRules says %q", r.Type, r.Release, releaseRules[r.Type])
			}
		}
	}
	if !found {
		t.Fatal("commit-analyzer not found in .releaserc.json")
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
	if _, err := AutoBump(dir, "main"); err == nil {
		t.Error("expected error when the branch has no commits")
	}
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "chore: tidy")
	if _, err := AutoBump(dir, "main"); err == nil {
		t.Error("expected error when no commit triggers a release")
	}
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "fix: bug")
	if got, err := AutoBump(dir, "main"); err != nil || got != "patch" {
		t.Errorf("got %q, %v", got, err)
	}
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "feat: thing")
	if got, _ := AutoBump(dir, "main"); got != "minor" {
		t.Errorf("got %q", got)
	}
	// The feat already on main must not count.
	gitIn(t, dir, "checkout", "-q", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "feat!: breaking, on main only")
	gitIn(t, dir, "checkout", "-q", "pr")
	if got, _ := AutoBump(dir, "main"); got != "minor" {
		t.Errorf("main-only commits leaked in: %q", got)
	}
}

func TestAutoBumpNoReleaseIsSentinel(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "init")
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "chore: x")
	if _, err := AutoBump(dir, "main"); !errors.Is(err, ErrNoRelease) {
		t.Errorf("got %v", err)
	}
}
