package cmd

import (
	"fmt"

	"github.com/McTalian/wow-build-tools/internal/locale"
	"github.com/spf13/cobra"
)

var localeMergeDir string

var localeMergeCmd = &cobra.Command{
	Use:   "merge",
	Short: "Resolve merge conflicts in locale files that only add keys under the token region",
	Long: `Run it in the middle of a conflicted "git merge" or "git rebase", for example
after the release wrote its locale keys back to the base branch while your PR
added keys under "--#region @project-version@".

For every conflicted .lua file directly in --dir it takes the three versions
from the git index. If one side only adds keys (or commented stubs, with the
comment lines above them) under the token region, the other side is kept as it
is and those keys are added under its token region. Either side may be the one
that adds, so merge and rebase work the same.

It refuses, writing nothing, if a conflicted locale file is anything else: a
changed or removed line, an added line that is not a key, a key outside the
token region, a key translated with different text on the other side, or a
conflict that is not in the file's content. Resolve those by hand.

Files are written, not staged. Check "git diff", then "git add" them and
continue the merge or rebase.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		files, err := locale.ResolveConflicts(localeMergeDir)
		if err != nil {
			return err
		}
		if len(files) == 0 {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "no conflicted locale files")
			return nil
		}
		if err := locale.WriteMerged(files); err != nil {
			return err
		}
		for _, f := range files {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "resolved %s\n", f.File)
		}
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), "review with git diff, then git add the files and continue")
		return nil
	},
}

func init() {
	localeCmd.AddCommand(localeMergeCmd)
	localeMergeCmd.Flags().StringVar(&localeMergeDir, "dir", ".", "Locale directory")
}
