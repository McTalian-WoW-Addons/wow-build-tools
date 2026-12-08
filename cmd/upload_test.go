package cmd

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
			defer tt.cmd.Flags().VisitAll(func(f *pflag.Flag) {
				// A slice appends its default to itself when set again.
				if slice, ok := f.Value.(pflag.SliceValue); ok {
					require.NoError(t, slice.Replace(nil))
				} else {
					require.NoError(t, f.Value.Set(f.DefValue))
				}
				f.Changed = false
			})

			err := tt.cmd.ValidateFlagGroups()
			if err == nil {
				err = tt.cmd.ValidateRequiredFlags()
			}
			assert.Equal(t, tt.valid, err == nil, "%v", err)
		})
	}
}
