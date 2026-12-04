package cmd

import (
	"encoding/json"
	"errors"
	"io"

	"github.com/McTalian/wow-build-tools/internal/prcheck"
	"github.com/spf13/cobra"
)

var releaseValidateParams struct {
	RepoRoot    string
	CommitsFile string
	Config      string
	Default     bool
}

// errPRInvalid makes the command exit non-zero once its result is printed.
var errPRInvalid = errors.New("pull request validation failed")

var releaseValidateCmd = &cobra.Command{
	Use:   "validate-pr <base> <head> <title> [squash-allowed] [rebase-allowed]",
	Short: "Validate a pull request's title and commits and pick its release labels",
	Long: `Lints the pull request title (what a squash merge would commit) and the commits
in <base>..<head> (what a rebase merge would keep), and prints a JSON result
with the release type of each and the labels the pull request should carry.

[squash-allowed] and [rebase-allowed] default to true; only "false" turns a way
of merging off. Exits non-zero when no allowed way of merging is valid, or when
the commits cannot be read.

--commits-file reads the commit messages from a JSON array of strings instead of
git, for callers that must not check out the pull request; <base> and <head> are
then ignored.

The allowed commit types and the release rules come from .wbt-release.yaml at the
top of the git repository containing --repo-root. Without the file the shared
addon rules apply.

So that a pull request cannot change the rules it is validated against, a
workflow that checks it out should pass the base branch's file with --config, or
--default-config when the base branch has none.

Put flags first and "--" before the arguments when the title is untrusted, so
that a title starting with "-" is not read as a flag:

  wow-build-tools release validate-pr --repo-root . -- "$BASE" "$HEAD" "$TITLE"`,
	Args: cobra.RangeArgs(3, 5),
	// Replaces the root setup: standard output must hold only the JSON result,
	// and the user's configuration file is not needed.
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		configureLogger()
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		cmd.SilenceErrors = true
		return runValidatePR(cmd.OutOrStdout(), args)
	},
}

// allowed reads an optional "false" argument.
func allowed(args []string, i int) bool {
	return len(args) <= i || args[i] != "false"
}

func runValidatePR(out io.Writer, args []string) error {
	result, err := prcheck.Validate(prcheck.Options{
		Base:          args[0],
		Head:          args[1],
		Title:         args[2],
		SquashAllowed: allowed(args, 3),
		RebaseAllowed: allowed(args, 4),
		RepoRoot:      releaseValidateParams.RepoRoot,
		CommitsFile:   releaseValidateParams.CommitsFile,
		ConfigFile:    releaseValidateParams.Config,
		DefaultConfig: releaseValidateParams.Default,
	})
	if err != nil {
		// The workflows read failures from the same JSON as results.
		return errors.Join(err, writeJSON(out, map[string]string{"error": err.Error()}))
	}
	if err := writeJSON(out, result); err != nil {
		return err
	}
	if !result.Valid {
		return errPRInvalid
	}
	return nil
}

func writeJSON(out io.Writer, v any) error {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(v)
}

func init() {
	releaseCmd.AddCommand(releaseValidateCmd)
	f := releaseValidateCmd.Flags()
	f.StringVar(&releaseValidateParams.RepoRoot, "repo-root", "", "Repository to read commits and the release config from (default: current directory)")
	f.StringVar(&releaseValidateParams.CommitsFile, "commits-file", "", "JSON array of commit messages to validate instead of the git history")
	f.StringVar(&releaseValidateParams.Config, "config", "", "Release config file to follow instead of the one in --repo-root")
	f.BoolVar(&releaseValidateParams.Default, "default-config", false, "Follow the shared addon rules, ignoring the config in --repo-root")
	releaseValidateCmd.MarkFlagsMutuallyExclusive("config", "default-config")
}
