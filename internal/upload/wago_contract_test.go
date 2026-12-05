package upload

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	wagoLookup      = "GET https://addons.wago.io/api/data/game"
	wagoUploadRoute = "POST https://addons.wago.io/api/projects/aBcD1234/version"
)

// The API docs give neither a success status nor a response body. The client
// accepts any 2xx and does not read the body.
var wagoAccepted = reply{status: 200}

func setWagoCommand(t *testing.T) {
	t.Helper()
	t.Setenv("WAGO_API_TOKEN", "test-wago-token")
	old := *UploadWagoParams
	UploadWagoParams.WagoId = "aBcD1234"
	t.Cleanup(func() { *UploadWagoParams = old })
}

func wagoRoutes(t *testing.T, uploadReplies ...reply) map[string][]reply {
	t.Helper()
	return map[string][]reply{
		wagoLookup:      {fixture(t, 200, "wago/game_data.json")},
		wagoUploadRoute: uploadReplies,
	}
}

func TestWagoContractRequests(t *testing.T) {
	setWagoCommand(t)
	setUploadInput(t, "release", 120107, 11509, 20506, 50504, 120199)
	replay := newReplayServer(t, wagoRoutes(t, wagoAccepted))

	require.NoError(t, RunUploadWago())

	require.Equal(t, []string{wagoLookup, wagoUploadRoute}, replay.calls())
	assert.Empty(t, replay.request(t, 0).header.Get("Authorization"), "the game data is public")

	upload := replay.request(t, 1)
	assert.Equal(t, "Bearer test-wago-token", upload.header.Get("Authorization"))
	assert.Equal(t, "application/json", upload.header.Get("Accept"))
	assert.Empty(t, upload.header.Get("x-api-token"))

	sent := parseForm(t, upload)
	assert.Equal(t, zipPart("file"), sent.files)
	require.Len(t, sent.fields, 1)
	// 12.1.99 is not in the recorded patch list, so it is left out.
	assert.JSONEq(t, `{
		"label": "MyAddon v1.2.3",
		"stability": "stable",
		"changelog": "## Changes\n\n- Fixed a thing\n",
		"supported_retail_patches": ["12.1.7"],
		"supported_classic_patches": ["1.15.9"],
		"supported_bc_patches": ["2.5.6"],
		"supported_mop_patches": ["5.5.4"]
	}`, sent.fields["metadata"])
}

func TestWagoContractStability(t *testing.T) {
	for input, want := range map[string]string{
		"alpha":   "alpha",
		"beta":    "beta",
		"release": "stable",
		"nightly": "alpha",
	} {
		t.Run(input, func(t *testing.T) {
			setWagoCommand(t)
			setUploadInput(t, input, 120107)
			replay := newReplayServer(t, wagoRoutes(t, wagoAccepted))

			require.NoError(t, RunUploadWago())

			metadata := parseForm(t, replay.request(t, 1)).fields["metadata"]
			assert.Contains(t, metadata, fmt.Sprintf(`"stability":%q`, want))
		})
	}
}

func TestWagoContractUploadErrors(t *testing.T) {
	errorBody := fixture(t, 400, "wago/error.json").body

	for _, failure := range uploadFailures(wagoAccepted, errorBody) {
		t.Run(failure.name, func(t *testing.T) {
			withFastRetries(t, 3)
			setWagoCommand(t)
			setUploadInput(t, "release", 120107)
			replay := newReplayServer(t, wagoRoutes(t, failure.replies...))

			assertUploadOutcome(t, replay, failure, RunUploadWago())
		})
	}
}

func TestWagoContractLookupErrors(t *testing.T) {
	setWagoCommand(t)
	errorBody := fixture(t, 401, "wago/error.json").body
	runLookupFailures(t, wagoLookup, RunUploadWago, []lookupFailure{
		{"401", reply{401, errorBody}, "could not fetch game versions: 401 Unauthorized"},
		{"500 with HTML", reply{500, "<html>Server Error</html>"}, "could not fetch game versions: 500"},
		{"truncated JSON", reply{200, `{"patches": {`}, "unexpected EOF"},
		{"wrong JSON shape", reply{200, `[]`}, "cannot unmarshal array"},
		{"no matching version", reply{200, `{"patches": {}}`}, "no game versions found"},
	})
}
