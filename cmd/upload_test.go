package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func resetFlags(t *testing.T, cmd *cobra.Command) {
	t.Helper()
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		// A slice appends its default to itself when set again.
		if slice, ok := f.Value.(pflag.SliceValue); ok {
			require.NoError(t, slice.Replace(nil))
		} else {
			require.NoError(t, f.Value.Set(f.DefValue))
		}
		f.Changed = false
	})
}

// An upload takes a manifest or the full set of its flags, not a mix.
func TestUploadFlags(t *testing.T) {
	full := []string{"--input", "a.zip", "--label", "a", "--interface-versions", "120107"}
	tests := []struct {
		name  string
		cmd   *cobra.Command
		flags []string
		valid bool
	}{
		{"manifest", wowiCmd, []string{"--manifest", "m.json"}, true},
		{"every flag", curseCmd, append([]string{"--curseId", "1"}, full...), true},
		{"nothing", wagoCmd, nil, false},
		{"missing project ID", wagoCmd, full, false},
		{"missing project version", wowiCmd, append([]string{"--wowiId", "1"}, full...), false},
		{"manifest and a flag", curseCmd, []string{"--manifest", "m.json", "--release-type", "release"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, tt.cmd.ParseFlags(tt.flags))
			defer resetFlags(t, tt.cmd)

			err := tt.cmd.ValidateFlagGroups()
			if err == nil {
				err = tt.cmd.ValidateRequiredFlags()
			}
			assert.Equal(t, tt.valid, err == nil, "%v", err)
		})
	}
}

// The default release type would skip WoWInterface and succeed, so the flag form
// has to name a known one. None of these cases gets as far as a request.
func TestUploadWowiNeedsAReleaseType(t *testing.T) {
	zip := filepath.Join(t.TempDir(), "a.zip")
	require.NoError(t, os.WriteFile(zip, []byte("zip"), 0o600))
	flags := []string{"upload", "wowi", "--no-splash", "--wowiId", "1", "--project-version", "v1",
		"--input", zip, "--label", "a", "--interface-versions", "120107"}

	for _, releaseType := range []string{"", "alpha", "beta", "relase", "Release"} {
		t.Run(releaseType, func(t *testing.T) {
			defer resetFlags(t, wowiCmd)
			args := flags
			if releaseType != "" {
				args = append(slices.Clone(flags), "--release-type", releaseType)
			}
			rootCmd.SetArgs(args)
			defer rootCmd.SetArgs(nil)

			err := rootCmd.Execute()

			switch releaseType {
			case "":
				assert.ErrorContains(t, err, "--release-type is required")
			case "alpha", "beta":
				assert.NoError(t, err)
			default:
				assert.ErrorContains(t, err, "use release, alpha or beta")
			}
		})
	}
}
