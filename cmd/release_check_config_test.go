package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runCheckConfigCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	logger.InitLogger()
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&bytes.Buffer{})
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
		releaseCheckConfigDir = "."
	})
	rootCmd.SetArgs(append([]string{"release", "check-config"}, args...))
	err := rootCmd.Execute()
	return out.String(), err
}

func TestReleaseCheckConfig(t *testing.T) {
	tests := []struct {
		name    string
		config  string // empty: no file
		want    string
		wantErr string
	}{
		{"no file", "", "no .wbt-release.yaml; defaults apply\n", ""},
		{"valid file", docsConfig, "ok\n", ""},
		{"unknown key", docsConfig + "brunches: [main]\n", "", "field brunches not found"},
		{"invalid bump", "source: commits\nrules: {feat: huge}\n", "", `rules.feat: "huge" is not major, minor or patch`},
		{"rule type not in types", "source: commits\nrules: {docs: patch}\ntypes: [feat]\n", "", "rules.docs: type is not in types"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := releaseTestRepo(t)
			if tt.config != "" {
				writeReleaseConfig(t, dir, tt.config)
			}
			// The file is found from anywhere in the repository.
			sub := filepath.Join(dir, "sub")
			require.NoError(t, os.Mkdir(sub, 0o755))

			out, err := runCheckConfigCmd(t, "--dir", sub)

			assert.Equal(t, tt.want, out)
			if tt.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

func TestReleaseCheckConfigSymlink(t *testing.T) {
	dir := releaseTestRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "real.yaml"), []byte(docsConfig), 0o644))
	require.NoError(t, os.Symlink("real.yaml", filepath.Join(dir, ".wbt-release.yaml")))

	out, err := runCheckConfigCmd(t, "--dir", dir)

	assert.Empty(t, out)
	assert.ErrorContains(t, err, ".wbt-release.yaml is a symlink")
}
