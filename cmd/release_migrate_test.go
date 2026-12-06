package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/cmdargs"
	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/McTalian/wow-build-tools/internal/release"
	"go.yaml.in/yaml/v4"
)

func runReleaseMigrate(t *testing.T, args ...string) (string, error) {
	t.Helper()
	logger.InitLogger()
	// Only stdout is returned: the splash screen may be written to stderr.
	var out, errOut bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errOut)
	rootCmd.SetArgs(append([]string{"release", "migrate", "--no-splash"}, args...))
	defer func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		releaseMigrateParams.Dir, releaseMigrateParams.Config, releaseMigrateParams.Output = ".", "", ""
		resetCommands()
	}()
	err := rootCmd.Execute()
	return out.String(), err
}

func TestReleaseMigratePrintsConfig(t *testing.T) {
	out, err := runReleaseMigrate(t, "--config", filepath.Join("..", "internal", "release", "testdata", "shared.releaserc.json"), "--output", "-")
	if err != nil {
		t.Fatal(err)
	}
	var cfg release.Config
	if err := yaml.Unmarshal([]byte(out), &cfg); err != nil {
		t.Fatalf("output is not YAML: %v\n%s", err, out)
	}
	want := release.DefaultConfig()
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("round trip:\ngot  %+v\nwant %+v", cfg, want)
	}
	if !strings.Contains(out, "# findings (1):") {
		t.Errorf("findings missing:\n%s", out)
	}
}

func TestReleaseMigrateWritesNewFile(t *testing.T) {
	dir := t.TempDir()
	for name, fixture := range map[string]string{".releaserc": "own.releaserc", ".releaserc.json": "shared.releaserc.json"} {
		data, err := os.ReadFile(filepath.Join("..", "internal", "release", "testdata", fixture))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dest := filepath.Join(t.TempDir(), "release.yaml")
	out, err := runReleaseMigrate(t, "--dir", dir, "--output", dest)
	if err != nil {
		t.Fatal(err)
	}
	// .releaserc takes precedence over .releaserc.json, which is reported.
	if !strings.Contains(out, "wrote "+dest) || !strings.Contains(out, "- .releaserc.json: ignored") {
		t.Errorf("stdout:\n%s", out)
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "dist/wow-build-tools") {
		t.Errorf("file:\n%s", data)
	}
	if _, err := runReleaseMigrate(t, "--dir", dir, "--output", dest); err == nil {
		t.Error("expected an error rather than overwriting")
	}
}

func TestReleaseMigrateErrors(t *testing.T) {
	if _, err := runReleaseMigrate(t, "--dir", t.TempDir()); err == nil {
		t.Error("expected an error without a config")
	}
}

func TestRenderMigrationKeepsFindingsInComments(t *testing.T) {
	out, err := renderMigration(release.Config{}, []release.Finding{{Setting: "a\nsource: x", Reason: "r"}})
	if err != nil || !strings.Contains(string(out), "# - a source: x: r\n") {
		t.Errorf("%v\n%s", err, out)
	}
	out, err = renderMigration(release.Config{}, nil)
	if err != nil || !strings.Contains(string(out), "# findings: none") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestReleaseMigrateKeepsSplashOffStdout(t *testing.T) {
	logger.InitLogger()
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs([]string{"release", "migrate", "--config", filepath.Join("..", "internal", "release", "testdata", "shared.releaserc.json"), "--output", "-"})
	defer func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		releaseMigrateParams.Config, releaseMigrateParams.Output = "", ""
		resetCommands()
	}()
	cmdargs.RootParams.NoSplash, cmdargs.RootParams.Boring = false, false
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stdout.String(), "source: commits\n") {
		t.Errorf("stdout:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "=====") {
		t.Errorf("splash missing from stderr:\n%s", stderr.String())
	}
}
