package upload

import (
	"fmt"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/changelog"
	"github.com/McTalian/wow-build-tools/internal/pkg"
	"github.com/McTalian/wow-build-tools/internal/toc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	curseLookup      = "GET https://wow.curseforge.com/api/game/wow/versions"
	curseUploadRoute = "POST https://wow.curseforge.com/api/projects/12345/upload-file"
)

func setCurseCommand(t *testing.T) {
	t.Helper()
	t.Setenv("CF_API_KEY", "test-cf-token")
	old := *UploadCurseParams
	UploadCurseParams.CurseId = "12345"
	t.Cleanup(func() { *UploadCurseParams = old })
}

func curseRoutes(t *testing.T, uploadReplies ...reply) map[string][]reply {
	t.Helper()
	return map[string][]reply{
		curseLookup:      {fixture(t, 200, "curseforge/game_versions.json")},
		curseUploadRoute: uploadReplies,
	}
}

func TestCurseContractRequests(t *testing.T) {
	setCurseCommand(t)
	setUploadInput(t, "release", 120107, 11509, 20506, 50504)
	replay := newReplayServer(t, curseRoutes(t, fixture(t, 200, "curseforge/upload_success.json")))

	require.NoError(t, RunUploadCurse())

	require.Equal(t, []string{curseLookup, curseUploadRoute}, replay.calls())

	lookup := replay.request(t, 0)
	assert.Equal(t, "test-cf-token", lookup.header.Get("x-api-token"))
	assert.Equal(t, "application/json", lookup.header.Get("Accept"))

	upload := replay.request(t, 1)
	assert.Equal(t, "test-cf-token", upload.header.Get("x-api-token"))
	assert.Equal(t, "application/json", upload.header.Get("Accept"))
	assert.Empty(t, upload.header.Get("Authorization"))

	sent := parseForm(t, upload)
	assert.Equal(t, zipPart("file"), sent.files)
	require.Len(t, sent.fields, 1)
	// 5.5.4 is not in the version list, so it is left out. 11.2.7 is in the
	// list but was not asked for.
	assert.JSONEq(t, `{
		"changelog": "## Changes\n\n- Fixed a thing\n",
		"changelogType": "markdown",
		"displayName": "MyAddon v1.2.3",
		"releaseType": "release",
		"gameVersions": [1001, 1002, 1003]
	}`, sent.fields["metadata"])
}

func TestCurseContractReleaseType(t *testing.T) {
	for input, want := range map[string]string{
		"alpha":   "alpha",
		"beta":    "beta",
		"release": "release",
		"nightly": "alpha",
	} {
		t.Run(input, func(t *testing.T) {
			setCurseCommand(t)
			setUploadInput(t, input, 120107)
			replay := newReplayServer(t, curseRoutes(t, fixture(t, 200, "curseforge/upload_success.json")))

			require.NoError(t, RunUploadCurse())

			metadata := parseForm(t, replay.request(t, 1)).fields["metadata"]
			assert.Contains(t, metadata, fmt.Sprintf(`"releaseType":%q`, want))
		})
	}
}

// `upload curse` has no .pkgmeta, so relations only reach the wire through
// UploadToCurse, which the build command calls.
func TestCurseContractRelations(t *testing.T) {
	setCurseCommand(t)
	setUploadInput(t, "release", 120107)
	tocFile := &toc.Toc{CurseId: "12345"}
	toc.AddGameVersion(toc.Retail, "12.1.7")
	replay := newReplayServer(t, curseRoutes(t, fixture(t, 200, "curseforge/upload_success.json")))

	require.NoError(t, UploadToCurse(UploadCurseArgs{
		TocFiles:    []*toc.Toc{tocFile},
		ZipPath:     UploadParams.Input,
		FileLabel:   UploadParams.Label,
		ReleaseType: "release",
		Changelog:   &changelog.Changelog{PreExistingFilePath: UploadParams.Changelog, MarkupType: changelog.TextMT},
		PkgMeta: &pkg.PkgMeta{
			EmbeddedLibraries:    []string{"libstub"},
			ToolsUsed:            []string{"some-tool"},
			RequiredDependencies: []string{"required-addon"},
			OptionalDependencies: []string{"optional-addon"},
		},
	}))

	assert.JSONEq(t, `{
		"changelog": "## Changes\n\n- Fixed a thing\n",
		"changelogType": "text",
		"displayName": "MyAddon v1.2.3",
		"releaseType": "release",
		"gameVersions": [1001],
		"relations": {"projects": [
			{"slug": "libstub", "type": "embeddedLibrary"},
			{"slug": "some-tool", "type": "tool"},
			{"slug": "required-addon", "type": "requiredDependency"},
			{"slug": "optional-addon", "type": "optionalDependency"}
		]}
	}`, parseForm(t, replay.request(t, 1)).fields["metadata"])
}

func TestCurseContractUploadErrors(t *testing.T) {
	success := fixture(t, 200, "curseforge/upload_success.json")
	errorBody := fixture(t, 400, "curseforge/error_bad_request.json").body

	for _, failure := range uploadFailures(success, errorBody) {
		t.Run(failure.name, func(t *testing.T) {
			withFastRetries(t, 3)
			setCurseCommand(t)
			setUploadInput(t, "release", 120107)
			replay := newReplayServer(t, curseRoutes(t, failure.replies...))

			assertUploadOutcome(t, replay, failure, RunUploadCurse())
		})
	}
}

func TestCurseContractLookupErrors(t *testing.T) {
	setCurseCommand(t)
	runLookupFailures(t, curseLookup, RunUploadCurse, []lookupFailure{
		{"401", fixture(t, 401, "curseforge/error_unauthorized.json"), "could not fetch game versions: 401 Unauthorized"},
		{"500 with HTML", reply{500, "<html>Server Error</html>"}, "could not fetch game versions: 500 Internal Server Error"},
		{"truncated JSON", reply{200, `[{"id": 1001,`}, "unexpected EOF"},
		{"wrong JSON shape", reply{200, `{"id": 1001}`}, "cannot unmarshal object"},
		{"no matching version", reply{200, `[]`}, "no game versions found"},
	})
}

// The BigWigs packager only uploads to CurseForge when the project id is
// numeric, and otherwise skips the upload without failing.
func TestCurseContractNonNumericIdSkipsUpload(t *testing.T) {
	cases := map[string]struct {
		flag  string
		tocId string
	}{
		"flag":      {flag: "my-addon"},
		"toc value": {tocId: "my-addon"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			setCurseCommand(t)
			UploadCurseParams.CurseId = tc.flag
			setUploadInput(t, "release", 120107)
			toc.AddGameVersion(toc.Retail, "12.1.7")
			replay := newReplayServer(t, curseRoutes(t, fixture(t, 200, "curseforge/upload_success.json")))

			require.NoError(t, UploadToCurse(UploadCurseArgs{
				TocFiles:    []*toc.Toc{{CurseId: tc.tocId}},
				CurseId:     tc.flag,
				ZipPath:     UploadParams.Input,
				FileLabel:   UploadParams.Label,
				ReleaseType: "release",
				Changelog:   &changelog.Changelog{PreExistingFilePath: UploadParams.Changelog, MarkupType: changelog.TextMT},
				PkgMeta:     &pkg.PkgMeta{},
			}))

			assert.Empty(t, replay.calls())
		})
	}
}
