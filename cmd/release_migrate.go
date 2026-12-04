package cmd

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/release"
	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
)

var releaseMigrateParams struct {
	Dir    string
	Config string
	Output string
}

var releaseMigrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Translate a semantic-release config into a wow-build-tools release config",
	Long: `Reads the semantic-release configuration in --dir (.releaserc or
.releaserc.json, in JSON form) and writes the equivalent wow-build-tools release
config to .wbt-release.yaml at the top of the git repository containing --dir,
which the release commands then read. The file ends with comments listing every
setting that could not be mapped; they are also printed. Findings do not make
the command fail.

--config reads one specific file instead of searching --dir.

--output writes to another path instead, which wow-build-tools does not read.
"--output -" prints the YAML and comments to stdout and writes nothing; the
splash screen goes to stderr, so stdout can be redirected.

Existing files are never overwritten.`,
	Args:        cobra.NoArgs,
	Annotations: map[string]string{splashOnStderr: ""},
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		p := releaseMigrateParams
		cfg, findings, err := readSemanticReleaseConfig(p.Dir, p.Config)
		if err != nil {
			return err
		}
		report, err := renderMigration(cfg, findings)
		if err != nil {
			return err
		}
		if p.Output == stdoutPath {
			_, err = cmd.OutOrStdout().Write(report)
			return err
		}
		path, err := migrationPath(p.Dir, p.Output)
		if err != nil {
			return err
		}
		if err := writeNewFile(path, report); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "wrote %s\n", path)
		writeFindings(cmd.OutOrStdout(), "", findings)
		return nil
	},
}

// stdoutPath is the --output value that prints instead of writing a file.
const stdoutPath = "-"

// migrationPath returns output, or when it is empty the release config file of
// the repository containing dir.
func migrationPath(dir, output string) (string, error) {
	if output != "" {
		return output, nil
	}
	top, ok, err := release.RepoTop(dir)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("%s is not in a git repository, so there is no place for %s; pass --output", dir, release.ConfigFileName)
	}
	return filepath.Join(top, release.ConfigFileName), nil
}

// readSemanticReleaseConfig reads path, or the configuration found in dir when
// path is empty.
func readSemanticReleaseConfig(dir, path string) (release.Config, []release.Finding, error) {
	var ignored []release.Finding
	if path == "" {
		var err error
		if path, ignored, err = release.FindReleaserc(dir); err != nil {
			return release.Config{}, nil, err
		}
	}
	cfg, findings, err := release.ReadReleaserc(path)
	return cfg, append(ignored, findings...), err
}

func renderMigration(cfg release.Config, findings []release.Finding) ([]byte, error) {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(cfg); err != nil {
		return nil, fmt.Errorf("encoding release config: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("encoding release config: %w", err)
	}
	b.WriteString("\n")
	writeFindings(&b, "# ", findings)
	return b.Bytes(), nil
}

// writeFindings lists the findings, one per line, each line starting with
// prefix.
func writeFindings(w io.Writer, prefix string, findings []release.Finding) {
	if len(findings) == 0 {
		_, _ = fmt.Fprintf(w, "%sfindings: none, every setting was mapped\n", prefix)
		return
	}
	_, _ = fmt.Fprintf(w, "%sfindings (%d):\n", prefix, len(findings))
	// Settings and reasons quote the input, which must not break out of the
	// line (and so out of a comment).
	oneLine := strings.NewReplacer("\r", " ", "\n", " ", "\u0085", " ", " ", " ", " ", " ")
	for _, f := range findings {
		_, _ = fmt.Fprintf(w, "%s- %s\n", prefix, oneLine.Replace(f.String()))
	}
}

func writeNewFile(path string, data []byte) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("creating output file: %w", err)
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()
	_, err = f.Write(data)
	return err
}

func init() {
	releaseCmd.AddCommand(releaseMigrateCmd)
	f := releaseMigrateCmd.Flags()
	f.StringVar(&releaseMigrateParams.Dir, "dir", ".", "Repository directory to search for a semantic-release config")
	f.StringVar(&releaseMigrateParams.Config, "config", "", "semantic-release config file to read (skips the search of --dir)")
	f.StringVar(&releaseMigrateParams.Output, "output", "", `New file to write, or "-" for stdout (default: .wbt-release.yaml at the repository top)`)
}
