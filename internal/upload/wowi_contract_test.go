package upload

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/changelog"
	"github.com/McTalian/wow-build-tools/internal/toc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	wowiLookup      = "GET https://api.wowinterface.com/addons/compatible.json"
	wowiUploadRoute = "POST https://api.wowinterface.com/addons/update"
)

// The API docs give 202 for an accepted update and no response body.
var wowiAccepted = reply{status: 202}

func setWowiCommand(t *testing.T) {
	t.Helper()
	t.Setenv("WOWI_API_TOKEN", "test-wowi-token")
	old := *UploadWowiParams
	UploadWowiParams.WowiId = "54321"
	UploadWowiParams.ProjectVersion = "v1.2.3"
	t.Cleanup(func() { *UploadWowiParams = old })
}

func wowiRoutes(t *testing.T, uploadReplies ...reply) map[string][]reply {
	t.Helper()
	return map[string][]reply{
		wowiLookup:      {fixture(t, 200, "wowinterface/compatible.json")},
		wowiUploadRoute: uploadReplies,
	}
}

func TestWowiContractRequests(t *testing.T) {
	setWowiCommand(t)
	setUploadInput(t, "release", 120107, 11509, 20506, 50504, 120199)
	replay := newReplayServer(t, wowiRoutes(t, wowiAccepted))

	require.NoError(t, RunUploadWowi())

	require.Equal(t, []string{wowiLookup, wowiUploadRoute}, replay.calls())
	assert.Empty(t, replay.request(t, 0).header.Get("x-api-token"), "the version list is public")

	upload := replay.request(t, 1)
	assert.Equal(t, "test-wowi-token", upload.header.Get("x-api-token"))
	assert.Equal(t, "application/json", upload.header.Get("Accept"))
	assert.Empty(t, upload.header.Get("Authorization"))

	sent := parseForm(t, upload)
	assert.Equal(t, zipPart("updatefile"), sent.files)
	// The order of "compatible" follows map iteration, so compare as a set.
	// 12.1.99 is not in the recorded list, so it is left out.
	assert.ElementsMatch(t, []string{"12.1.7", "1.15.9", "2.5.6", "5.5.4"}, strings.Split(sent.fields["compatible"], ","))
	delete(sent.fields, "compatible")
	assert.Equal(t, map[string]string{
		"id":        "54321",
		"version":   "v1.2.3",
		"archive":   "No",
		"changelog": changelogContent,
	}, sent.fields)
}

// `upload wowi` has no archive flag, so archiving the old file is only
// reachable through UploadToWowi, which the build command calls.
func TestWowiContractArchiveOld(t *testing.T) {
	setWowiCommand(t)
	setUploadInput(t, "release", 120107)
	toc.AddGameVersion(toc.Retail, "12.1.7")
	replay := newReplayServer(t, wowiRoutes(t, wowiAccepted))

	require.NoError(t, UploadToWowi(UploadWowiArgs{
		TocFiles:       []*toc.Toc{{WowiId: "54321"}},
		ProjectVersion: "v1.2.3",
		ZipPath:        UploadParams.Input,
		Changelog:      &changelog.Changelog{PreExistingFilePath: UploadParams.Changelog},
		ReleaseType:    "release",
		WowiArchiveOld: true,
	}))

	assert.Equal(t, map[string]string{
		"id":         "54321",
		"version":    "v1.2.3",
		"compatible": "12.1.7",
		"changelog":  changelogContent,
	}, parseForm(t, replay.request(t, 1)).fields)
}

// Anything but a full release would replace the download everyone gets, so not
// even the version lookup is made.
func TestWowiContractPreReleasesSendNothing(t *testing.T) {
	for _, releaseType := range []string{"alpha", "beta", ""} {
		t.Run(releaseType, func(t *testing.T) {
			setWowiCommand(t)
			setUploadInput(t, releaseType, 120107)
			replay := newReplayServer(t, nil)

			require.NoError(t, RunUploadWowi())

			assert.Empty(t, replay.calls())
		})
	}
}

// A manifest naming a WoWInterface project for a pre-release uploads nothing.
func TestWowiContractPreReleaseManifestSendsNothing(t *testing.T) {
	t.Setenv("WOWI_API_TOKEN", "test-wowi-token")
	setUploadInput(t, "release")
	path := filepath.Join(t.TempDir(), "upload-manifest.json")
	require.NoError(t, os.WriteFile(path, []byte(
		`{"schema": 1, "zip": "a.zip", "wowiId": "54321", "releaseType": "beta", "gameVersions": ["12.1.7"]}`), 0o600))
	replay := newReplayServer(t, nil)

	require.NoError(t, RunUploadManifest(path, WowiDistro))

	assert.Empty(t, replay.calls())
}

func TestWowiContractUploadErrors(t *testing.T) {
	errorBody := fixture(t, 405, "wowinterface/error_missing_fields.json").body
	failures := append(uploadFailures(wowiAccepted, errorBody),
		uploadFailure{"recorded 403", []reply{fixture(t, 403, "wowinterface/error_unauthorized.json")}, 1, "upload failed: 403 Forbidden"},
	)

	for _, failure := range failures {
		t.Run(failure.name, func(t *testing.T) {
			withFastRetries(t, 3)
			setWowiCommand(t)
			setUploadInput(t, "release", 120107)
			replay := newReplayServer(t, wowiRoutes(t, failure.replies...))

			assertUploadOutcome(t, replay, failure, RunUploadWowi())
		})
	}
}

func TestWowiContractLookupErrors(t *testing.T) {
	setWowiCommand(t)
	runLookupFailures(t, wowiLookup, RunUploadWowi, []lookupFailure{
		{"403", fixture(t, 403, "wowinterface/error_unauthorized.json"), "could not fetch game versions: 403 Forbidden"},
		{"500 with HTML", reply{500, "<html>Server Error</html>"}, "could not fetch game versions: 500 Internal Server Error"},
		{"truncated JSON", reply{200, `[{"id": "12.1.7",`}, "unexpected EOF"},
		{"wrong JSON shape", reply{200, `{"id": "12.1.7"}`}, "cannot unmarshal object"},
		{"no matching version", reply{200, `[]`}, "no game versions found"},
		{"only other versions", reply{200, `[{"id": "1.15.9"}]`}, "no game versions found"},
	})
}
