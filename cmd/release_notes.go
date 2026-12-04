package cmd

import (
	"fmt"

	"github.com/McTalian/wow-build-tools/internal/release"
	"github.com/spf13/cobra"
)

var releaseNotesParams struct {
	releaseRangeParams
	RepoURL string
	Date    string
}

var releaseNotesCmd = &cobra.Command{
	Use:   "notes",
	Short: "Render the release notes for a commit range",
	Long: `Renders markdown release notes for the commits in a range, in the style of
semantic-release's conventionalcommits preset: a version header with a compare
link, breaking changes, then a section per commit type with commit and issue
links. Prints nothing to stdout when the range triggers no release.

The range is chosen, and .wbt-release.yaml is read for the rules and sections,
as for "release next". Links point at the origin remote
unless --repo-url is given, and the date is that of the --to commit (UTC)
unless --date is given.`,
	Args:              cobra.NoArgs,
	PersistentPreRunE: releasePreRunE,
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		p := releaseNotesParams
		cfg, err := release.LoadConfig(p.Dir)
		if err != nil {
			return err
		}
		plan, err := release.PlanRange(cfg, p.Dir, p.From, p.To)
		if err != nil {
			return err
		}
		if plan.Next == "" {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "no release: nothing in %s triggers one, so there are no notes\n", describeRange(plan))
			return nil
		}
		opts, err := notesOptions(plan, p.Dir, p.RepoURL, p.Date)
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(cmd.OutOrStdout(), release.RenderNotes(cfg, plan.Entries, opts))
		return err
	},
}

func notesOptions(plan release.RangePlan, dir, repoURL, date string) (opts release.NotesOptions, err error) {
	opts = release.NotesOptions{
		Version:     plan.Next,
		PreviousTag: plan.PreviousTag,
		CurrentTag:  "v" + plan.Next,
		Date:        date,
	}
	if repoURL != "" {
		opts.Repo, err = release.ParseRepo(repoURL)
	} else {
		opts.Repo, err = release.OriginRepo(dir)
	}
	if err != nil {
		return opts, fmt.Errorf("finding the repository to link to (see --repo-url): %w", err)
	}
	if opts.Date == "" {
		opts.Date, err = release.CommitDate(dir, plan.To)
	}
	return opts, err
}

func init() {
	releaseCmd.AddCommand(releaseNotesCmd)
	addReleaseRangeFlags(releaseNotesCmd, &releaseNotesParams.releaseRangeParams)
	f := releaseNotesCmd.Flags()
	f.StringVar(&releaseNotesParams.RepoURL, "repo-url", "", "Repository URL to link to (default: the origin remote)")
	f.StringVar(&releaseNotesParams.Date, "date", "", "Release date as YYYY-MM-DD (default: the --to commit's date in UTC)")
}
