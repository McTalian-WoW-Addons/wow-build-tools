package locale

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const enNext = "header\n\n--#region next\nL[\"A\"] = \"A\"\n--#endregion\n\n--#region 1.40.0\nL[\"B\"] = \"B\"\n--#endregion\n"
const deNext = "header\n\n--#region next\n-- L[\"A\"] = \"A\"\n--#endregion\n\n--#region 1.40.0\n-- L[\"B\"] = \"B\"\n--#endregion\n"

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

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

func TestResolveRewritesAllFilesAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "enUS.lua", enNext)
	write(t, dir, "deDE.lua", deNext)
	write(t, dir, "frFR.lua", "no regions here\n")
	v := Version{1, 41, 0}

	res, err := Resolve(dir, v, Options{})
	if err != nil {
		t.Fatal(err)
	}
	changed := 0
	for _, r := range res {
		if r.Changed {
			changed++
		}
	}
	if changed != 2 {
		t.Errorf("changed = %d, want 2", changed)
	}
	for _, f := range []string{"enUS.lua", "deDE.lua"} {
		got := read(t, dir, f)
		if strings.Contains(got, "region next") || !strings.Contains(got, "--#region 1.41.0\n") {
			t.Errorf("%s not rewritten:\n%s", f, got)
		}
	}
	if read(t, dir, "frFR.lua") != "no regions here\n" {
		t.Error("untouched file modified")
	}

	before := read(t, dir, "enUS.lua")
	res, err = Resolve(dir, v, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Changed {
			t.Errorf("second run changed %s", r.File)
		}
	}
	if read(t, dir, "enUS.lua") != before {
		t.Error("second run altered content")
	}
}

func TestResolveRefusesOnConflictAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "deDE.lua", deNext)
	conflict := "--#region next\nL[\"A\"] = \"A\"\n--#endregion\n\n--#region 1.41.0\nL[\"Z\"] = \"Z\"\n--#endregion\n"
	write(t, dir, "enUS.lua", conflict)

	_, err := Resolve(dir, Version{1, 41, 0}, Options{})
	if err == nil || !strings.Contains(err.Error(), "enUS.lua") {
		t.Fatalf("expected refusal naming enUS.lua, got %v", err)
	}
	if read(t, dir, "deDE.lua") != deNext || read(t, dir, "enUS.lua") != conflict {
		t.Error("files modified despite refusal")
	}
}

func TestResolveMergesIdenticalExistingRegion(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "enUS.lua", "--#region next\nL[\"A\"] = \"A\"\n--#endregion\n\n--#region 1.41.0\nL[\"A\"] = \"A\"\n--#endregion\n")
	if _, err := Resolve(dir, Version{1, 41, 0}, Options{}); err != nil {
		t.Fatal(err)
	}
	want := "--#region 1.41.0\nL[\"A\"] = \"A\"\n--#endregion\n"
	if got := read(t, dir, "enUS.lua"); got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestResolveUnterminatedNext(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "enUS.lua", "--#region next\nL[\"A\"] = \"A\"\n")
	if _, err := Resolve(dir, Version{1, 41, 0}, Options{}); err == nil {
		t.Error("expected error")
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

const enDrift = "header\n\n--#region 1.41.0\nL[\"A\"] = \"A\"\n--#endregion\n\n--#region 1.40.0\nL[\"B\"] = \"B\"\n--#endregion\n"

func baseWith(names ...string) func(string) map[string]bool {
	return func(string) map[string]bool {
		m := map[string]bool{}
		for _, n := range names {
			m[n] = true
		}
		return m
	}
}

func TestRewriteUnreleasedRenamesDriftedRegion(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "enUS.lua", enDrift)
	write(t, dir, "deDE.lua", strings.ReplaceAll(enDrift, "L[", "-- L["))
	opts := Options{RewriteUnreleased: true, BaseRegions: baseWith("1.40.0")}
	if _, err := Resolve(dir, Version{1, 42, 0}, opts); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"enUS.lua", "deDE.lua"} {
		got := read(t, dir, f)
		if !strings.Contains(got, "--#region 1.42.0") || strings.Contains(got, "--#region 1.41.0") || !strings.Contains(got, "--#region 1.40.0") {
			t.Errorf("%s: unexpected content:\n%s", f, got)
		}
	}
	// Idempotent, and a no-op without the flag.
	res, err := Resolve(dir, Version{1, 42, 0}, opts)
	if err != nil || res[0].Changed || res[1].Changed {
		t.Errorf("second run: %v %v", res, err)
	}
}

func TestRewriteUnreleasedOffByDefault(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "enUS.lua", enDrift)
	if _, err := Resolve(dir, Version{1, 42, 0}, Options{BaseRegions: baseWith("1.40.0")}); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, "enUS.lua") != enDrift {
		t.Error("file changed without --rewrite-unreleased")
	}
}

func TestRewriteUnreleasedRefusals(t *testing.T) {
	t.Run("top region released on base", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "enUS.lua", enDrift)
		opts := Options{RewriteUnreleased: true, BaseRegions: baseWith("1.41.0", "1.40.0")}
		if _, err := Resolve(dir, Version{1, 42, 0}, opts); err == nil {
			t.Error("expected refusal")
		}
		if read(t, dir, "enUS.lua") != enDrift {
			t.Error("file modified")
		}
	})
	t.Run("collides with existing region", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "enUS.lua", enDrift)
		opts := Options{RewriteUnreleased: true, BaseRegions: baseWith("1.40.0")}
		if _, err := Resolve(dir, Version{1, 40, 0}, opts); err == nil {
			t.Error("expected refusal")
		}
	})
	t.Run("both next and an unreleased region", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "enUS.lua", "--#region next\nL[\"N\"] = \"N\"\n--#endregion\n\n"+enDrift)
		opts := Options{RewriteUnreleased: true, BaseRegions: baseWith("1.40.0")}
		if _, err := Resolve(dir, Version{1, 42, 0}, opts); err == nil {
			t.Error("expected refusal")
		}
	})
	t.Run("next above released regions still resolves", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "enUS.lua", enNext)
		opts := Options{RewriteUnreleased: true, BaseRegions: baseWith("1.40.0")}
		if _, err := Resolve(dir, Version{1, 41, 0}, opts); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "enUS.lua", enDrift)
	base := Options{BaseRegions: baseWith("1.40.0")}
	if p, err := Check(dir, Version{1, 41, 0}, base); err != nil || len(p) != 0 {
		t.Errorf("matching version: %v %v", p, err)
	}
	if p, _ := Check(dir, Version{1, 42, 0}, base); len(p) != 1 {
		t.Errorf("drifted: %v", p)
	}
	write(t, dir, "enUS.lua", enNext)
	if p, _ := Check(dir, Version{1, 41, 0}, base); len(p) != 1 {
		t.Errorf("leftover next: %v", p)
	}
	// A branch that adds no regions passes whatever the version.
	write(t, dir, "enUS.lua", strings.SplitN(enDrift, "--#region 1.41.0", 2)[0]+"--#region 1.40.0\nL[\"B\"] = \"B\"\n--#endregion\n")
	if p, _ := Check(dir, Version{1, 42, 0}, base); len(p) != 0 {
		t.Errorf("no new regions: %v", p)
	}
}

func TestBaseRegionsFromGit(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	loc := filepath.Join(dir, "Addon", "locale")
	if err := os.MkdirAll(loc, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, loc, "enUS.lua", strings.SplitN(enDrift, "--#region 1.41.0", 2)[0]+"--#region 1.40.0\nL[\"B\"] = \"B\"\n--#endregion\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "checkout", "-q", "-b", "pr")
	write(t, loc, "enUS.lua", enDrift)
	write(t, loc, "newLoc.lua", enDrift)
	f, err := BaseRegionsFromGit(loc, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got := f(filepath.Join(loc, "enUS.lua")); !got["1.40.0"] || got["1.41.0"] {
		t.Errorf("enUS base regions: %v", got)
	}
	if got := f(filepath.Join(loc, "newLoc.lua")); len(got) != 0 {
		t.Errorf("new file should have no base regions: %v", got)
	}
}

func TestAddedRegions(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "enUS.lua", enDrift)
	got, err := AddedRegions(dir, Options{BaseRegions: baseWith("1.40.0")})
	if err != nil || len(got) != 1 || !strings.Contains(got[0], "1.41.0") {
		t.Errorf("got %v, %v", got, err)
	}
	if got, _ := AddedRegions(dir, Options{BaseRegions: baseWith("1.40.0", "1.41.0")}); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}
