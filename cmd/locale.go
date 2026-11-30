package cmd

import (
	"fmt"

	"github.com/McTalian/wow-build-tools/internal/locale"
	"github.com/spf13/cobra"
)

var localeCmd = &cobra.Command{
	Use:   "locale",
	Short: "Tools related to addon locale files",
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

var localeResolveParams struct {
	Bump string
	Dir  string
	Tag  string
}

var localeResolveCmd = &cobra.Command{
	Use:   "resolve",
	Short: "Rewrite the placeholder locale region to the pending release version",
	Long: `Rewrites the placeholder "--#region next" to "--#region <version>" in every
locale .lua file in --dir, where <version> is the latest git tag plus --bump.

The command is idempotent (files without a "next" region are left alone) and
refuses, changing nothing, if a region for the pending version already exists
with different content. Exits non-zero on any refusal.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		p := localeResolveParams
		cmd.SilenceUsage = true
		v, err := locale.PendingVersion(p.Dir, p.Bump, p.Tag)
		if err != nil {
			return err
		}
		results, err := locale.Resolve(p.Dir, v)
		if err != nil {
			return err
		}
		changed := 0
		for _, r := range results {
			if r.Changed {
				changed++
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "updated %s\n", r.File)
			}
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "pending version %s: %d of %d locale files updated\n", v, changed, len(results))
		return nil
	},
}

func init() {
	rootCmd.AddCommand(localeCmd)
	localeCmd.AddCommand(localeResolveCmd)
	f := localeResolveCmd.Flags()
	f.StringVar(&localeResolveParams.Bump, "bump", "", "Release bump level: major, minor or patch (required)")
	f.StringVar(&localeResolveParams.Dir, "dir", ".", "Locale directory (also used to find the git repository for tags)")
	f.StringVar(&localeResolveParams.Tag, "tag", "", "Latest tag override (skips git tag lookup)")
	_ = localeResolveCmd.MarkFlagRequired("bump")
}
