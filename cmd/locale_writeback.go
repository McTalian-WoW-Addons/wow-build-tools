package cmd

import (
	"fmt"

	"github.com/McTalian/wow-build-tools/internal/locale"
	"github.com/spf13/cobra"
)

var localeWriteBackParams struct {
	Dir           string
	Check         bool
	IgnoreDeleted []string
}

var localeWriteBackCmd = &cobra.Command{
	Use:   "writeback",
	Short: "Move released locale keys from the token region to their version region",
	Long: `Moves keys under "--#region @project-version@" that a release already shipped
into a region named for that release, in every locale .lua file in --dir. Keys
that no release has shipped stay under the token, so running it again is safe.

A key is released if the newest MAJOR.MINOR.PATCH tag reachable from HEAD has
it in enUS.lua; pre-release tags do not count. It needs the full history and
tags.

It fails if an enUS.lua holding one of those keys was deleted since a tag,
because it may be this one, moved. If it is another file, pass its path from
the repository root to --ignore-deleted.

--check writes nothing and exits non-zero if any key would move.`,
	Args: cobra.NoArgs,
	// Hidden until the PR checks and release workflow accept the token region.
	Hidden: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		p := localeWriteBackParams
		cmd.SilenceUsage = true
		plan, err := locale.PlanWriteBack(p.Dir, p.IgnoreDeleted...)
		if err != nil {
			return err
		}
		if len(plan) == 0 {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "no released keys under the token region")
			return nil
		}
		for _, m := range plan {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s: %d released key(s) under the token region\n", m.File, m.Keys)
		}
		if p.Check {
			command := "wow-build-tools locale writeback --dir " + locale.ShellQuote(p.Dir)
			for _, path := range p.IgnoreDeleted {
				command += " --ignore-deleted " + locale.ShellQuote(path)
			}
			return fmt.Errorf("released keys are still under the token region\nrun: %s", command)
		}
		if err := locale.Apply(plan); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "updated %d locale file(s)\n", len(plan))
		return nil
	},
}

func init() {
	localeCmd.AddCommand(localeWriteBackCmd)
	f := localeWriteBackCmd.Flags()
	f.StringVar(&localeWriteBackParams.Dir, "dir", ".", "Locale directory")
	f.BoolVar(&localeWriteBackParams.Check, "check", false, "Write nothing; fail if any released key would move")
	f.StringArrayVar(&localeWriteBackParams.IgnoreDeleted, "ignore-deleted", nil, "Deleted enUS.lua that is another file, from the repository root (repeatable)")
}
