package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocaleResolveStaleTagWarning(t *testing.T) {
	git := func(dir string, args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	origin, clone := t.TempDir(), filepath.Join(t.TempDir(), "clone")
	git(origin, "init", "-q")
	if err := os.WriteFile(filepath.Join(origin, "enUS.lua"), []byte("local L = {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(origin, "add", "enUS.lua")
	git(origin, "commit", "-q", "-m", "init")
	git(origin, "tag", "v1.0.0")
	git(origin, "clone", "-q", origin, clone)
	git(origin, "tag", "v1.0.1")

	saved := localeResolveParams
	t.Cleanup(func() {
		localeResolveParams = saved
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})
	run := func(tag string) (string, string) {
		t.Helper()
		localeResolveParams = saved
		var out, errOut bytes.Buffer
		rootCmd.SetOut(&out)
		rootCmd.SetErr(&errOut)
		rootCmd.SetArgs([]string{"locale", "resolve", "--bump", "patch", "--dir", clone, "--tag", tag})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String(), errOut.String()
	}
	const message = "origin has tag v1.0.1, newer than any local tag, so pending version 1.0.1 may already be released; run: git fetch --tags"

	t.Setenv("GITHUB_ACTIONS", "")
	out, warning := run("")
	if warning != "warning: "+message+"\n" || !strings.Contains(out, "pending version 1.0.1:") {
		t.Errorf("out %q, warning %q", out, warning)
	}
	if _, warning = run("v1.0.0"); warning != "" {
		t.Errorf("--tag: warning %q", warning)
	}
	t.Setenv("CI", "true")
	t.Setenv("GITHUB_ACTIONS", "true")
	if _, warning = run(""); warning != "::warning::"+message+"\n" {
		t.Errorf("actions: warning %q", warning)
	}
}
