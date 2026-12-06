package upload

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The `upload` subcommands require an ID flag, so "0" leaves nowhere to upload.
func TestUploadCommandIdZeroSendsNothing(t *testing.T) {
	for name, test := range map[string]struct {
		set func(*testing.T)
		run func() error
	}{
		"curse": {func(t *testing.T) { setCurseCommand(t); UploadCurseParams.CurseId = "0" }, RunUploadCurse},
		"wowi":  {func(t *testing.T) { setWowiCommand(t); UploadWowiParams.WowiId = "0" }, RunUploadWowi},
		"wago":  {func(t *testing.T) { setWagoCommand(t); UploadWagoParams.WagoId = "0" }, RunUploadWago},
	} {
		t.Run(name, func(t *testing.T) {
			test.set(t)
			setUploadInput(t, "release", 120107)
			replay := newReplayServer(t, nil)

			require.NoError(t, test.run())

			assert.Empty(t, replay.calls())
		})
	}
}
