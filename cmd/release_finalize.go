package cmd

import (
	"github.com/McTalian/wow-build-tools/internal/release"
	"github.com/spf13/cobra"
)

var releaseFinalizeParams struct {
	releasePublishArgs
	Tag           string
	RequireAssets []string
}

var releaseFinalizeCmd = &cobra.Command{
	Use:   "finalize --tag <tag>",
	Short: "Publish a draft release once its assets are attached",
	Long: `Completes a release that "release publish" left as a draft, which it does with
github.draft: true in the release config.

Steps, in order:
  1. Check that the draft has release.json and every zip it lists, all fully
     uploaded. A release that is not an addon names its assets with
     --require-asset instead, once per asset.
  2. Publish it, keeping its name and notes.
  3. Comment on and label the pull requests and issues in it, as "release
     publish" does for a release that is not a draft.

Run it again after a failure: a release that is already published is not
changed, and nothing is commented on twice. Do not run it on a release made
before github.draft was set: one announced by another tool is announced again.

It needs the tag and the whole history (fetch-depth: 0) in this clone, and
GITHUB_TOKEN (or GH_TOKEN).`,
	Args:              cobra.NoArgs,
	PersistentPreRunE: releasePreRunE,
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		p := releaseFinalizeParams
		cfg, err := release.LoadConfig(p.Dir)
		if err != nil {
			return err
		}
		opts, err := publishOptions(p.releasePublishArgs)
		if err != nil {
			return err
		}
		opts.Out = cmd.OutOrStdout()
		opts.RequiredAssets = p.RequireAssets
		return release.Finalize(cfg, p.Tag, opts)
	},
}

func init() {
	releaseCmd.AddCommand(releaseFinalizeCmd)
	f := releaseFinalizeCmd.Flags()
	f.StringVar(&releaseFinalizeParams.Tag, "tag", "", "Tag of the draft release")
	f.StringVar(&releaseFinalizeParams.Dir, "dir", ".", "Directory in the git repository of the release")
	f.StringVar(&releaseFinalizeParams.RepoURL, "repo-url", "", "Repository URL of the release (default: the origin remote)")
	f.BoolVar(&releaseFinalizeParams.DryRun, "dry-run", false, "Print what would be done without changing anything")
	f.StringArrayVar(&releaseFinalizeParams.RequireAssets, "require-asset", nil, "Asset the draft must have, instead of release.json and its zips (repeatable)")
	if err := releaseFinalizeCmd.MarkFlagRequired("tag"); err != nil {
		panic(err)
	}
}
