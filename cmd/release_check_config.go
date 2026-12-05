package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/McTalian/wow-build-tools/internal/release"
	"github.com/spf13/cobra"
)

var releaseCheckConfigDir string

var releaseCheckConfigCmd = &cobra.Command{
	Use:   "check-config",
	Short: "Check that the repository's .wbt-release.yaml loads",
	Long: `Loads .wbt-release.yaml from the top of the git repository containing --dir, as
every release command does, and prints "ok", or that the defaults apply when
there is no file. Exits non-zero with the loader's error when the file does not
load: an unknown or repeated key, an unsupported value, or a rule for a type
that is not in types. A symlinked file is rejected too.

Run it on a pull request that may change the file. A file that does not load
fails every command that reads it once merged.`,
	Args: cobra.NoArgs,
	// Replaces the root setup: the user's configuration file is not needed.
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		configureLogger()
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		return runCheckConfig(cmd.OutOrStdout(), releaseCheckConfigDir)
	},
}

func runCheckConfig(out io.Writer, dir string) error {
	found, err := hasReleaseConfig(dir)
	if err != nil {
		return err
	}
	if _, err := release.LoadConfig(dir); err != nil {
		return err
	}
	message := "ok"
	if !found {
		message = fmt.Sprintf("no %s; defaults apply", release.ConfigFileName)
	}
	_, err = fmt.Fprintln(out, message)
	return err
}

// hasReleaseConfig reports whether release.LoadConfig reads a file for dir. A
// symlink is an error: it loads in a checkout, but the base commit's config is
// read with "git show", which returns the link's target instead of the file.
func hasReleaseConfig(dir string) (bool, error) {
	top, ok, err := release.RepoTop(dir)
	if err != nil || !ok {
		return false, err
	}
	info, err := os.Lstat(filepath.Join(top, release.ConfigFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return false, fmt.Errorf("%s is a symlink; make it a regular file", release.ConfigFileName)
	}
	return true, nil
}

func init() {
	releaseCmd.AddCommand(releaseCheckConfigCmd)
	releaseCheckConfigCmd.Flags().StringVar(&releaseCheckConfigDir, "dir", ".", "Directory in the git repository to check")
}
