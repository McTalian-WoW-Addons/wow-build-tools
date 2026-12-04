package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runReleaseValidate runs "release validate-pr" and returns its standard output.
func runReleaseValidate(t *testing.T, args ...string) (string, error) {
	t.Helper()
	logger.InitLogger()
	var out, errOut bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errOut)
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
		resetValidateFlags(t)
	})
	rootCmd.SetArgs(append([]string{"release", "validate-pr"}, args...))
	err := rootCmd.Execute()
	// The workflows capture both streams into one JSON file.
	assert.Empty(t, errOut.String())
	return out.String(), err
}

func resetValidateFlags(t *testing.T) {
	releaseValidateCmd.Flags().VisitAll(func(f *pflag.Flag) {
		require.NoError(t, f.Value.Set(f.DefValue))
		f.Changed = false
	})
}

func commitsFileWith(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "commits.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestReleaseValidatePR(t *testing.T) {
	commits := commitsFileWith(t, `["fix: a"]`)
	tests := []struct {
		name    string
		args    []string
		want    string
		wantErr bool
	}{
		{"both ways by default", []string{"--commits-file", commits, "--", "x", "y", "fix: b <c>"},
			`{"squashValid":true,"titleType":"fix","titleReleaseType":"patch","rebaseValid":true,"commitReleaseType":"patch",` +
				`"valid":true,"consistent":true,"labels":["squash-valid","rebase-valid","release:patch"]}`, false},
		{"rebase off", []string{"x", "y", "feat: b", "true", "false"},
			`{"squashValid":true,"titleType":"feat","titleReleaseType":"minor","rebaseValid":false,"valid":true,` +
				`"labels":["squash-valid","release:minor"]}`, false},
		{"title that looks like a flag", []string{"--", "x", "y", "--commits-file=/etc/passwd", "true", "false"},
			`{"squashValid":false,"titleType":"unknown","titleReleaseType":"no-release","rebaseValid":false,"valid":false}`, true},
		{"invalid", []string{"x", "y", "feat: b", "false", "false"},
			`{"squashValid":false,"rebaseValid":false,"valid":false}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runReleaseValidate(t, tt.args...)
			assert.Equal(t, tt.wantErr, err != nil, "error: %v", err)
			assert.JSONEq(t, tt.want, out)
		})
	}
}

func TestReleaseValidatePRReportsReadErrorsAsJSON(t *testing.T) {
	out, err := runReleaseValidate(t, "--commits-file", filepath.Join(t.TempDir(), "none.json"), "x", "y", "feat: b")
	require.Error(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.Contains(t, got["error"], "reading commits file")
	assert.NotContains(t, got, "valid")
}

func TestReleaseHelp(t *testing.T) {
	logger.InitLogger()
	t.Cleanup(func() { rootCmd.SetArgs(nil) })
	rootCmd.SetArgs([]string{"release", "--no-splash"})
	assert.NoError(t, rootCmd.Execute())
}
