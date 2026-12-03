package release

import (
	"os"
	"os/exec"
	"testing"
)

func TestBump(t *testing.T) {
	v, _ := ParseVersion("v1.40.2")
	for bump, want := range map[string]string{"major": "2.0.0", "minor": "1.41.0", "patch": "1.40.3"} {
		got, err := v.Bump(bump)
		if err != nil || got.String() != want {
			t.Errorf("%s: got %v, %v want %s", bump, got, err, want)
		}
	}
	if _, err := v.Bump("huge"); err == nil {
		t.Error("expected error for invalid bump")
	}
	if _, err := ParseVersion("1.2"); err == nil {
		t.Error("expected parse error")
	}
}

func TestPendingVersionFromGitTags(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("commit", "-q", "--allow-empty", "-m", "init")
	for _, tag := range []string{"1.9.0", "v1.40.1", "1.40.0", "nightly"} {
		run("tag", tag)
	}
	v, err := PendingVersion(dir, "minor", "")
	if err != nil || v.String() != "1.41.0" {
		t.Errorf("got %v, %v", v, err)
	}
	v, err = PendingVersion(dir, "patch", "2.0.0")
	if err != nil || v.String() != "2.0.1" {
		t.Errorf("override: got %v, %v", v, err)
	}
	if _, err := PendingVersion(t.TempDir(), "minor", ""); err == nil {
		t.Error("expected error outside a repo")
	}
}
