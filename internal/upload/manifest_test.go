package upload

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/changelog"
	"github.com/McTalian/wow-build-tools/internal/pkg"
	"github.com/McTalian/wow-build-tools/internal/toc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestManifestProjectIds(t *testing.T) {
	tocs := []*toc.Toc{{CurseId: "1", WowiId: "2", WagoId: "abc"}}
	tests := []struct {
		name string
		args ManifestArgs
		want []string
	}{
		{"from the TOC", ManifestArgs{TocFiles: tocs}, []string{"1", "2", "abc"}},
		{"unset by flag", ManifestArgs{TocFiles: tocs, CurseId: "0", WowiId: "0", WagoId: "0"}, []string{"", "", ""}},
		{"none", ManifestArgs{}, []string{"", "", ""}},
		{"alpha", ManifestArgs{TocFiles: tocs, ReleaseType: "alpha"}, []string{"1", "", "abc"}},
		{"beta", ManifestArgs{TocFiles: tocs, ReleaseType: "beta"}, []string{"1", "", "abc"}},
		{"only localization", ManifestArgs{TocFiles: tocs, OnlyLocalization: true}, []string{"", "2", "abc"}},
		{"non-numeric Curse ID", ManifestArgs{CurseId: "slug"}, []string{"", "", ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.args.ReleaseType == "" {
				tt.args.ReleaseType = "release"
			}

			curseId, wowiId, wagoId, err := projectIds(tt.args)

			require.NoError(t, err)
			assert.Equal(t, tt.want, []string{curseId, wowiId, wagoId})
		})
	}
}

func TestManifestRejectsDifferingProjectIds(t *testing.T) {
	_, _, _, err := projectIds(ManifestArgs{TocFiles: []*toc.Toc{{WagoId: "a"}, {WagoId: "b"}}})

	assert.ErrorIs(t, err, ErrMultipleWagoIds)
}

func TestManifestMustSitNextToTheZip(t *testing.T) {
	dir := t.TempDir()

	err := WriteManifest(filepath.Join(dir, "manifest.json"), ManifestArgs{
		ZipPath: filepath.Join(dir, "release", "a.zip"), Changelog: &changelog.Changelog{}, PkgMeta: &pkg.PkgMeta{},
	})

	assert.ErrorContains(t, err, "must be next to")
}

func TestUploadManifestThatCannotBeUsed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upload-manifest.json")
	assert.ErrorContains(t, RunUploadManifest(path, CurseDistro), "could not read")

	require.NoError(t, os.WriteFile(path, []byte(`{"schema": 99, "curseId": "1"}`), 0o644))
	assert.ErrorContains(t, RunUploadManifest(path, CurseDistro), "schema 99")
}

// A platform the package has no project on is not an error, and nothing else of
// the manifest is read.
func TestUploadManifestWithoutAProject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upload-manifest.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"schema": 1, "zip": "missing.zip"}`), 0o644))

	for _, distro := range []Distro{CurseDistro, WowiDistro, WagoDistro} {
		assert.NoError(t, RunUploadManifest(path, distro), distro)
	}
}
