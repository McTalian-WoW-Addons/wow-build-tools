//go:build linux

// Package fixtures_test holds wbt-fixtures-upload.yml and its scripts to their
// limits. Nothing here reaches a distro: wbt is either a stand-in script, or the
// real binary behind a proxy that answers every request itself.
package fixtures_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

const repoRoot = "../.."

type distro struct {
	name     string
	job      string
	idVar    string
	testID   string
	tokenVar string
	success  string
}

var distros = []distro{
	{"curse", "curseforge", "CURSE_PROJECT_ID", "1853737", "CF_API_KEY", "Successfully uploaded to CurseForge!"},
	{"wago", "wago", "WAGO_PROJECT_ID", "aN0ajQ6j", "WAGO_API_TOKEN", "Successfully uploaded to Wago.io!"},
	{"wowi", "wowinterface", "WOWI_PROJECT_ID", "27348", "WOWI_API_TOKEN", "Successfully uploaded to WoW Interface!"},
}

// The listings of wow-build-tools itself, which no fixture upload may reach.
var realListings = []string{"1198075", "26905", "QKywW7N7"}

type step struct {
	Uses string            `yaml:"uses"`
	Run  string            `yaml:"run"`
	Env  map[string]string `yaml:"env"`
	With map[string]any    `yaml:"with"`
}

type job struct {
	If          string            `yaml:"if"`
	Uses        string            `yaml:"uses"`
	Env         map[string]string `yaml:"env"`
	Permissions map[string]string `yaml:"permissions"`
	Steps       []step            `yaml:"steps"`
}

type workflow struct {
	On          map[string]any    `yaml:"on"`
	Permissions map[string]string `yaml:"permissions"`
	Concurrency any               `yaml:"concurrency"`
	Env         map[string]string `yaml:"env"`
	Jobs        map[string]job    `yaml:"jobs"`
}

func readRepoFile(t *testing.T, path string) string {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(repoRoot, path))
	require.NoError(t, err)
	return string(contents)
}

// code drops comment lines.
func code(text string) string {
	return regexp.MustCompile(`(?m)^\s*#.*$`).ReplaceAllString(text, "")
}

func uploadWorkflow(t *testing.T) (workflow, string) {
	t.Helper()
	text := readRepoFile(t, ".github/workflows/wbt-fixtures-upload.yml")
	var parsed workflow
	require.NoError(t, yaml.Unmarshal([]byte(text), &parsed))
	return parsed, code(text)
}

func TestUploadWorkflowRunsOnlyOnMain(t *testing.T) {
	parsed, _ := uploadWorkflow(t)

	assert.ElementsMatch(t, []string{"push", "workflow_dispatch"}, keys(parsed.On))
	assert.Equal(t, map[string]any{"branches": []any{"main"}}, parsed.On["push"])
	assert.Nil(t, parsed.Concurrency, "a concurrency group cancels queued runs")
	assert.Empty(t, parsed.Permissions)
	for name, j := range parsed.Jobs {
		assert.True(t, strings.HasPrefix(j.If, "github.ref == 'refs/heads/main'"), "job %s: if: %s", name, j.If)
		assert.Equal(t, map[string]string{"contents": "read"}, j.Permissions, "job %s", name)
		assert.Empty(t, j.Uses, "job %s calls another workflow", name)
		assert.Empty(t, j.Env, "job %s", name)
		assertNoStoredCredential(t, name, j)
	}
}

// Its test project is missing (#395), so no push may try it.
func TestWoWInterfaceUploadIsManualOnly(t *testing.T) {
	parsed, _ := uploadWorkflow(t)

	assert.Equal(t, "github.ref == 'refs/heads/main' && github.event_name == 'workflow_dispatch'", parsed.Jobs["wowinterface"].If)
}

func assertNoStoredCredential(t *testing.T, name string, j job) {
	t.Helper()
	for _, s := range j.Steps {
		if strings.HasPrefix(s.Uses, "actions/checkout@") {
			assert.Equal(t, false, s.With["persist-credentials"], "job %s", name)
		}
	}
}

func TestUploadWorkflowTokensReachOnlyTheirUploadStep(t *testing.T) {
	parsed, text := uploadWorkflow(t)

	assert.Equal(t, len(distros), strings.Count(text, "secrets"), "a secret is used outside the upload steps")
	for _, d := range distros {
		steps := parsed.Jobs[d.job].Steps
		require.NotEmpty(t, steps, d.job)
		last := steps[len(steps)-1]
		assert.Equal(t, map[string]string{d.tokenVar: "${{ secrets." + d.tokenVar + " }}"}, last.Env)
		assert.True(t, strings.HasPrefix(last.Run, "tests/fixtures/upload.sh "+d.name+" "), last.Run)
		assert.Equal(t, d.testID, parsed.Env[d.idVar])
	}
	assert.Len(t, parsed.Env, len(distros))
}

func TestUploadWorkflowHasNoOtherWayOut(t *testing.T) {
	_, text := uploadWorkflow(t)
	script := code(readRepoFile(t, "tests/fixtures/upload.sh"))

	for _, forbidden := range append([]string{"GITHUB_TOKEN", "GITHUB_OAUTH", "github.token", "inherit", "discord", "git push", "git tag"}, realListings...) {
		assert.NotContains(t, strings.ToLower(text+script), strings.ToLower(forbidden))
	}
	assert.Contains(t, text, "--force-alpha --skipUpload")
}

func TestPullRequestFixturesStaySecretFree(t *testing.T) {
	text := code(readRepoFile(t, ".github/workflows/wbt-fixtures.yml"))

	assert.NotContains(t, text, "secrets")
	assert.Contains(t, text, "skip-upload: true")
	assert.NotContains(t, code(readRepoFile(t, ".github/workflows/wbt-pr.yml")), "wbt-fixtures-upload")
}

func TestFixtureNamesNoDistroProject(t *testing.T) {
	tocs, err := filepath.Glob("addon/WBTReleaseProcessChecker/*.toc")
	require.NoError(t, err)
	require.NotEmpty(t, tocs)
	for _, path := range append(tocs, "addon/WBTReleaseProcessChecker/.pkgmeta") {
		contents, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.NotRegexp(t, `X-(Curse-Project|WoWI|Wago)-ID`, string(contents), path)
	}
}

// The script fails an upload whose success line it does not see.
func TestSuccessLinesMatchTheUploaders(t *testing.T) {
	sources := map[string]string{"curse": "curse.go", "wago": "wago.go", "wowi": "wowi.go"}
	for _, d := range distros {
		assert.Contains(t, readRepoFile(t, "internal/upload/"+sources[d.name]), `"`+d.success+`"`)
	}
}

func keys(m map[string]any) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	return names
}

type scriptRun struct {
	distro distro
	wbt    string
	env    map[string]string
}

// run executes upload.sh with only the given environment, so that no token of
// the machine running the tests can reach it.
func (r scriptRun) run(t *testing.T) (string, error) {
	t.Helper()
	release := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(release, "fixture-alpha.zip"), []byte("zip bytes"), 0o644))
	script, err := filepath.Abs("upload.sh")
	require.NoError(t, err)

	cmd := exec.Command("bash", script, r.distro.name, r.wbt, release)
	env := map[string]string{
		"PATH":               os.Getenv("PATH"),
		"HOME":               t.TempDir(),
		"GITHUB_SHA":         "0123456789abcdef0123456789abcdef01234567",
		"GITHUB_RUN_NUMBER":  "7",
		"GITHUB_RUN_ATTEMPT": "2",
		r.distro.idVar:       r.distro.testID,
		r.distro.tokenVar:    "fake-token",
	}
	for name, value := range r.env {
		env[name] = value
	}
	for name, value := range env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// standIn writes a wbt stand-in that records its arguments, then runs body.
func standIn(t *testing.T, body string) (wbt, argsFile string) {
	t.Helper()
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	wbt = filepath.Join(dir, "wbt")
	script := "#!/usr/bin/env bash\nprintf '%s\\n' \"$@\" >'" + argsFile + "'\n" + body + "\n"
	require.NoError(t, os.WriteFile(wbt, []byte(script), 0o755))
	return wbt, argsFile
}

func TestUploadScriptRefusesBeforeRunningWbt(t *testing.T) {
	for _, d := range distros {
		wrong := append([]string{"", "0", d.testID + "0"}, realListings...)
		cases := []map[string]string{{d.tokenVar: ""}}
		for _, id := range wrong {
			cases = append(cases, map[string]string{d.idVar: id})
		}
		for _, env := range cases {
			wbt, argsFile := standIn(t, "echo '"+d.success+"'")
			out, err := scriptRun{distro: d, wbt: wbt, env: env}.run(t)
			assert.Error(t, err, "%s %v: %s", d.name, env, out)
			assert.NoFileExists(t, argsFile, "%s %v ran wbt", d.name, env)
		}
	}
}

func TestUploadScriptFailsWithoutAnUpload(t *testing.T) {
	for _, d := range distros {
		for _, body := range []string{"echo 'Skipping upload'", "echo '" + d.success + "'; exit 1"} {
			wbt, _ := standIn(t, body)
			out, err := scriptRun{distro: d, wbt: wbt}.run(t)
			assert.Error(t, err, "%s %q: %s", d.name, body, out)
		}
	}
}

func TestUploadScriptArguments(t *testing.T) {
	for _, d := range distros {
		wbt, argsFile := standIn(t, "echo '"+d.success+"'")
		out, err := scriptRun{distro: d, wbt: wbt}.run(t)
		require.NoError(t, err, out)

		recorded, err := os.ReadFile(argsFile)
		require.NoError(t, err)
		args := strings.Join(strings.Fields(string(recorded)), " ")
		assert.True(t, strings.HasPrefix(args, "--boring upload "+d.name+" "), args)
		assert.Regexp(t, `--(curseId|wagoId|wowiId) `+d.testID+` `, args)
		assert.Contains(t, args, "--interface-versions 11509,20506,50504,120105,120107 ")
		if d.name == "wowi" {
			assert.Contains(t, args, "--project-version alpha-0123456-7.2")
		} else {
			assert.Contains(t, args, "--release-type alpha")
		}
	}
}
