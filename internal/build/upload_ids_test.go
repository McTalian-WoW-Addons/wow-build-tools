package build

// Where `build` uploads to. Each test builds a throwaway addon and answers every
// HTTP request in process, so nothing reaches a distro.

import (
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/McTalian/wow-build-tools/internal/toc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	curseVersionsURL = "https://wow.curseforge.com/api/game/wow/versions"
	wagoVersionsURL  = "https://addons.wago.io/api/data/game"
	wowiVersionsURL  = "https://api.wowinterface.com/addons/compatible.json"
	wowiUpdateURL    = "https://api.wowinterface.com/addons/update"
)

func curseUploadURL(id string) string {
	return "https://wow.curseforge.com/api/projects/" + id + "/upload-file"
}

func wagoUploadURL(id string) string {
	return "https://addons.wago.io/api/projects/" + id + "/version"
}

func licenseURL(id string) string {
	return "https://www.wowace.com/project/" + id + "/license"
}

// fakeDistros stands in for http.DefaultTransport. It never dials.
type fakeDistros struct {
	t       *testing.T
	mu      sync.Mutex
	calls   []string
	wowiIds []string
}

func (f *fakeDistros) RoundTrip(req *http.Request) (*http.Response, error) {
	url := req.URL.String()
	body := "{}"
	switch url {
	case curseVersionsURL:
		body = f.fixture("curseforge/game_versions.json")
	case wagoVersionsURL:
		body = f.fixture("wago/game_data.json")
	case wowiVersionsURL:
		body = f.fixture("wowinterface/compatible.json")
	}
	if strings.HasSuffix(url, "/license") {
		body = "<div><p>license text</p></div>"
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, url)
	if url == wowiUpdateURL {
		f.wowiIds = append(f.wowiIds, formField(f.t, req, "id"))
	}

	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

func (f *fakeDistros) fixture(name string) string {
	contents, err := os.ReadFile(filepath.Join("..", "upload", "testdata", filepath.FromSlash(name)))
	assert.NoError(f.t, err)
	return string(contents)
}

func formField(t *testing.T, req *http.Request, name string) string {
	_, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if !assert.NoError(t, err) {
		return ""
	}
	form, err := multipart.NewReader(req.Body, params["boundary"]).ReadForm(1 << 20)
	if !assert.NoError(t, err) {
		return ""
	}
	return strings.Join(form.Value[name], ",")
}

// sent returns the sorted requests whose URL contains host.
func (f *fakeDistros) sent(host string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var matched []string
	for _, call := range f.calls {
		if strings.Contains(call, host) {
			matched = append(matched, call)
		}
	}
	slices.Sort(matched)
	return matched
}

func fakeNetwork(t *testing.T) *fakeDistros {
	t.Helper()
	fake := &fakeDistros{t: t}
	old := http.DefaultTransport
	http.DefaultTransport = fake
	t.Cleanup(func() { http.DefaultTransport = old })
	return fake
}

func setEnv(t *testing.T, env map[string]string) {
	t.Helper()
	for name, value := range env {
		t.Setenv(name, value)
	}
}

// isolateGit hides the machine's git config and supplies an identity, so that
// commits behave the same with or without one configured.
func isolateGit(t *testing.T) {
	t.Helper()
	setEnv(t, map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME":     "Test",
		"GIT_AUTHOR_EMAIL":    "test@example.com",
		"GIT_COMMITTER_NAME":  "Test",
		"GIT_COMMITTER_EMAIL": "test@example.com",
	})
}

// isolateEnv replaces every credential a build could pick up with a fake one.
// Build reads no .env file; only the cobra root command does.
func isolateEnv(t *testing.T) {
	t.Helper()
	setEnv(t, map[string]string{
		"CF_API_KEY":     "fake-cf-token",
		"WAGO_API_TOKEN": "fake-wago-token",
		"WOWI_API_TOKEN": "fake-wowi-token",
		"GITHUB_OAUTH":   "",
		"GITHUB_TOKEN":   "",
		"GITHUB_OUTPUT":  "",
		"GITHUB_ACTIONS": "",
		"HOME":           t.TempDir(),
	})
}

const addonName = "IdAddon"

// idLines returns the TOC lines that name suffix's projects.
func idLines(suffix string) string {
	return "## X-Curse-Project-ID: 11" + suffix + "\n" +
		"## X-WoWI-ID: 22" + suffix + "\n" +
		"## X-Wago-ID: wago" + suffix + "\n"
}

// newAddon commits an addon with the given TOC files, keyed by file name suffix.
func newAddon(t *testing.T, pkgmeta string, tocs map[string]string) string {
	t.Helper()
	isolateGit(t)
	dir := filepath.Join(t.TempDir(), addonName)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	files := map[string]string{".pkgmeta": "package-as: " + addonName + "\n" + pkgmeta, "Core.lua": "-- core\n"}
	for suffix, ids := range tocs {
		files[addonName+suffix+".toc"] = "## Interface: 120107\n## Title: " + addonName + "\n" + ids + "Core.lua\n"
	}
	for name, contents := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644))
	}
	for _, args := range [][]string{
		{"init", "-q"},
		// Not GitHub, so no build here creates a GitHub release.
		{"remote", "add", "origin", "https://git.example.invalid/test/IdAddon.git"},
		{"add", "."},
		{"commit", "-q", "-m", "feat: init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	return dir
}

func buildAddon(t *testing.T, dir string, args BuildArgs) (*fakeDistros, error) {
	t.Helper()
	isolateEnv(t)
	fake := fakeNetwork(t)
	toc.ResetGameVersions()
	t.Cleanup(toc.ResetGameVersions)
	logger.InitLogger()

	args.TopDir = dir
	args.ReleaseDir = filepath.Join(dir, ".release")
	args.ForceRelease = true
	args.SkipExternals = true
	return fake, Build(&args)
}

type wantUploads struct {
	curse, wowi, wago string // project ID uploaded to; empty means no request at all
}

func assertUploads(t *testing.T, fake *fakeDistros, want wantUploads) {
	t.Helper()
	var curse, wowi, wago, wowiIds []string
	if want.curse != "" {
		curse = []string{curseUploadURL(want.curse), curseVersionsURL}
		slices.Sort(curse)
	}
	if want.wowi != "" {
		wowi = []string{wowiVersionsURL, wowiUpdateURL}
		slices.Sort(wowi)
		wowiIds = []string{want.wowi}
	}
	if want.wago != "" {
		wago = []string{wagoUploadURL(want.wago), wagoVersionsURL}
		slices.Sort(wago)
	}
	assert.Equal(t, curse, fake.sent("curseforge.com"), "CurseForge")
	assert.Equal(t, wowi, fake.sent("wowinterface.com"), "WoWInterface")
	assert.Equal(t, wowiIds, fake.wowiIds, "WoWInterface ID")
	assert.Equal(t, wago, fake.sent("wago.io"), "Wago")
}

func TestBuildUploadIds(t *testing.T) {
	oneToc := map[string]string{"": idLines("1")}
	noIds := map[string]string{"": ""}
	differing := map[string]string{"_Mainline": idLines("1"), "_Vanilla": idLines("2")}
	flags := BuildArgs{CurseId: "119", WowiId: "229", WagoId: "wago9"}
	unset := BuildArgs{CurseId: "0", WowiId: "0", WagoId: "0"}
	fromFlags := wantUploads{curse: "119", wowi: "229", wago: "wago9"}

	for _, test := range []struct {
		name string
		tocs map[string]string
		args BuildArgs
		want wantUploads
	}{
		{"TOC IDs without flags", oneToc, BuildArgs{}, wantUploads{"111", "221", "wago1"}},
		{"flags override the TOC", oneToc, flags, fromFlags},
		{"0 skips every distro", oneToc, unset, wantUploads{}},
		{"flags without a TOC ID", noIds, flags, fromFlags},
		{"0 without a TOC ID", noIds, unset, wantUploads{}},
		{"no ID anywhere", noIds, BuildArgs{}, wantUploads{}},
		{"flags settle differing TOC IDs", differing, flags, fromFlags},
		{"0 settles differing TOC IDs", differing, unset, wantUploads{}},
		{"curseId alone", oneToc, BuildArgs{CurseId: "119"}, wantUploads{"119", "221", "wago1"}},
		{"wowiId alone", oneToc, BuildArgs{WowiId: "229"}, wantUploads{"111", "229", "wago1"}},
		{"wagoId alone", oneToc, BuildArgs{WagoId: "wago9"}, wantUploads{"111", "221", "wago9"}},
		{"curseId 0 alone", oneToc, BuildArgs{CurseId: "0"}, wantUploads{"", "221", "wago1"}},
		{"wowiId 0 alone", oneToc, BuildArgs{WowiId: "0"}, wantUploads{"111", "", "wago1"}},
		{"wagoId 0 alone", oneToc, BuildArgs{WagoId: "0"}, wantUploads{"111", "221", ""}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake, err := buildAddon(t, newAddon(t, "", test.tocs), test.args)

			require.NoError(t, err)
			assertUploads(t, fake, test.want)
		})
	}
}

func TestBuildUploadDifferingTocIdsWithoutFlags(t *testing.T) {
	dir := newAddon(t, "", map[string]string{"_Mainline": idLines("1"), "_Vanilla": idLines("2")})

	fake, err := buildAddon(t, dir, BuildArgs{})

	require.ErrorContains(t, err, "multiple Curse IDs found")
	require.ErrorContains(t, err, "multiple WoW Interface IDs found")
	require.ErrorContains(t, err, "multiple Wago IDs found")
	assertUploads(t, fake, wantUploads{})
}

func TestBuildLicenseCurseId(t *testing.T) {
	const license = "license-output: LICENSE.txt\n"
	oneToc := map[string]string{"": idLines("1")}
	noIds := map[string]string{"": ""}
	sameIds := map[string]string{"_Mainline": idLines("1"), "_Vanilla": idLines("1")}
	someIds := map[string]string{"_Mainline": idLines("1"), "_Vanilla": ""}
	differing := map[string]string{"_Mainline": idLines("1"), "_Vanilla": idLines("2")}

	for _, test := range []struct {
		name, curseId string
		tocs          map[string]string
		want          []string
	}{
		{"flag", "119", oneToc, []string{licenseURL("119")}},
		{"flag overrides the TOC", "119", differing, []string{licenseURL("119")}},
		{"0 downloads nothing", "0", oneToc, nil},
		{"TOC ID without a flag", "", oneToc, []string{licenseURL("111")}},
		{"TOC files with the same ID", "", sameIds, []string{licenseURL("111")}},
		{"TOC ID in only some TOC files", "", someIds, []string{licenseURL("111")}},
		{"no ID anywhere", "", noIds, nil},
		{"differing TOC IDs download nothing", "", differing, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := newAddon(t, license, test.tocs)

			fake, err := buildAddon(t, dir, BuildArgs{CurseId: test.curseId, SkipUpload: true})

			require.NoError(t, err)
			assert.Equal(t, test.want, fake.sent("wowace.com"))
			_, statErr := os.Stat(filepath.Join(dir, ".release", addonName, "LICENSE.txt"))
			assert.Equal(t, test.want == nil, os.IsNotExist(statErr), "license file in the package")
		})
	}

	t.Run("a license in the repo is not downloaded", func(t *testing.T) {
		dir := newAddon(t, license, oneToc)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "LICENSE.txt"), []byte("mine"), 0o644))

		fake, err := buildAddon(t, dir, BuildArgs{SkipUpload: true})

		require.NoError(t, err)
		assert.Empty(t, fake.sent("wowace.com"))
	})
}

// Like the BigWigs packager's -L, OnlyLocalization skips CurseForge alone.
func TestBuildOnlyLocalizationSkipsCurseForge(t *testing.T) {
	for _, test := range []struct {
		name string
		args BuildArgs
		want wantUploads
	}{
		{"-L", BuildArgs{OnlyLocalization: true}, wantUploads{"", "221", "wago1"}},
		{"-L with -p", BuildArgs{OnlyLocalization: true, CurseId: "119"}, wantUploads{"", "221", "wago1"}},
		{"without -L", BuildArgs{}, wantUploads{"111", "221", "wago1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := newAddon(t, "", map[string]string{"": idLines("1")})

			fake, err := buildAddon(t, dir, test.args)

			require.NoError(t, err)
			assertUploads(t, fake, test.want)
		})
	}
}
