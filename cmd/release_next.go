package cmd

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/cmdargs"
	"github.com/McTalian/wow-build-tools/internal/release"
	"github.com/spf13/cobra"
)

type releaseRangeParams struct {
	Dir  string
	From string
	To   string
}

var releaseNextParams releaseRangeParams

var releaseNextCmd = &cobra.Command{
	Use:   "next",
	Short: "Print the next version and the commits that call for it",
	Long: `Prints the version that the commits in a range release, with the bump and
the commits that trigger it, or says that there is no release. Nothing is
tagged or published.

The range runs from --from (default: the highest MAJOR.MINOR.PATCH tag
reachable from --to) to --to (default: HEAD). Pass both to replay a past
release. A repository with no version tag releases 1.0.0.

The release rules come from .wbt-release.yaml at the top of the git repository
containing --dir, as it is in the working tree, even when replaying an older
range. Without the file the shared addon rules apply.

In GitHub Actions (when GITHUB_OUTPUT is set) it also writes the outputs
version (empty when there is no release), bump and released.`,
	Args:              cobra.NoArgs,
	PersistentPreRunE: releasePreRunE,
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		p := releaseNextParams
		cfg, err := release.LoadConfig(p.Dir)
		if err != nil {
			return err
		}
		plan, err := release.PlanRange(cfg, p.Dir, p.From, p.To)
		if err != nil {
			return err
		}
		printNext(cmd.OutOrStdout(), plan)
		return writeNextOutputs(os.Getenv("GITHUB_OUTPUT"), plan)
	},
}

// releasePreRunE is the root setup without the splash screen, which would end
// up inside the output these commands are there to produce.
func releasePreRunE(cmd *cobra.Command, args []string) error {
	cmdargs.RootParams.NoSplash = true
	return preRunE(cmd, args)
}

func addReleaseRangeFlags(cmd *cobra.Command, p *releaseRangeParams) {
	f := cmd.Flags()
	f.StringVar(&p.Dir, "dir", ".", "Directory in the git repository to release")
	f.StringVar(&p.From, "from", "", "Ref the range starts after (default: the latest version tag reachable from --to)")
	f.StringVar(&p.To, "to", "HEAD", "Ref the range ends at")
}

func describeRange(plan release.RangePlan) string {
	if plan.From == "" {
		return fmt.Sprintf("the history of %s", plan.To)
	}
	return fmt.Sprintf("%s..%s", plan.From, plan.To)
}

func printNext(w io.Writer, plan release.RangePlan) {
	if plan.Next == "" {
		_, _ = fmt.Fprintf(w, "no release: none of the %d commits in %s triggers one\n", plan.CommitCount(), describeRange(plan))
		return
	}
	reason := plan.Bump + " bump from " + plan.PreviousTag
	if plan.PreviousTag == "" {
		reason = "first release"
	}
	_, _ = fmt.Fprintf(w, "next version: %s (%s)\n%d of the %d commits in %s trigger a release:\n",
		plan.Next, reason, len(plan.Triggers), plan.CommitCount(), describeRange(plan))
	for _, t := range plan.Triggers {
		header, _, _ := strings.Cut(t.Entry.Message, "\n")
		_, _ = fmt.Fprintf(w, "  %-5s  %.7s  %s\n", t.Bump, t.Entry.Hash, header)
	}
}

// writeNextOutputs appends the GitHub Actions step outputs to path, if set.
func writeNextOutputs(path string, plan release.RangePlan) (err error) {
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("opening GITHUB_OUTPUT: %w", err)
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}()
	_, err = fmt.Fprintf(f, "version=%s\nbump=%s\nreleased=%t\n", plan.Next, plan.Bump, plan.Next != "")
	return err
}

func init() {
	releaseCmd.AddCommand(releaseNextCmd)
	addReleaseRangeFlags(releaseNextCmd, &releaseNextParams)
}
