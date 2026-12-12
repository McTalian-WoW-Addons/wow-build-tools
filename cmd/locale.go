package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/github"
	"github.com/McTalian/wow-build-tools/internal/locale"
	"github.com/McTalian/wow-build-tools/internal/release"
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
	Bump              string
	Dir               string
	Tag               string
	Base              string
	RewriteUnreleased bool
	Check             bool
}

var localeResolveCmd = &cobra.Command{
	Use:   "resolve",
	Short: "Rewrite the placeholder locale region to the pending release version",
	Long: `Rewrites the placeholder "--#region next" to "--#region <version>" in every
locale .lua file in --dir, where <version> is the latest git tag plus --bump.

The command is idempotent (files without a "next" region are left alone) and
refuses, changing nothing, if a region for the pending version already exists
with different content. Exits non-zero on any refusal.

--bump auto derives the level from the conventional-commit messages between
the merge base with --base and HEAD and prints what it chose. The rules come
from .wbt-release.yaml at the top of the git repository; without that file feat
is minor and fix/perf/locale/toc are patch. "!" in the header or a line
starting "BREAKING CHANGE", in any case, is always major.
A commit that git's "This reverts commit" line marks as a revert is at least a
patch; the "revert:" type alone releases nothing. A revert and the commit it
reverts count for nothing when both are in the range.

--rewrite-unreleased repairs drift: when a file has no "next" region and its
top versioned region was added by this branch (absent at the merge base) but is
no longer the pending version, that region is renamed to the pending version.

--check writes nothing and exits non-zero if any region this branch added is
not the pending version.

Without --tag, a warning is printed when origin has a newer version tag than the
local clone. It changes neither the result nor the exit code.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		p := localeResolveParams
		cmd.SilenceUsage = true
		bump := p.Bump
		if bump == "auto" {
			cfg, err := release.LoadConfig(p.Dir)
			if err != nil {
				return err
			}
			if bump, err = release.AutoBump(cfg, p.Dir, p.Base); err != nil {
				if p.Check && errors.Is(err, release.ErrNoRelease) {
					return checkNoRelease(cmd, p.Dir, p.Base)
				}
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "bump auto: %s (from commits since %s)\n", bump, p.Base)
		}
		v, err := release.PendingVersion(p.Dir, bump, p.Tag)
		if err != nil {
			return err
		}
		if p.Tag == "" {
			warnStaleTags(cmd, p.Dir, v)
		}
		opts := locale.Options{RewriteUnreleased: p.RewriteUnreleased}
		if p.RewriteUnreleased || p.Check {
			if opts.BaseRegions, err = locale.BaseRegionsFromGit(p.Dir, p.Base); err != nil {
				return err
			}
		}
		if p.Check {
			problems, err := locale.Check(p.Dir, v, opts)
			if err != nil {
				return err
			}
			if len(problems) > 0 {
				return fmt.Errorf("locale regions are not at pending version %s:\n  %s\nrun: wow-build-tools locale resolve --dir %s --bump auto --rewrite-unreleased",
					v, strings.Join(problems, "\n  "), p.Dir)
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "locale regions match pending version %s\n", v)
			return nil
		}
		results, err := locale.Resolve(p.Dir, v, opts)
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
	f.StringVar(&localeResolveParams.Bump, "bump", "", "Release bump level: major, minor, patch or auto (required)")
	f.StringVar(&localeResolveParams.Dir, "dir", ".", "Locale directory (also used to find the git repository for tags)")
	f.StringVar(&localeResolveParams.Tag, "tag", "", "Latest tag override (skips git tag lookup)")
	f.StringVar(&localeResolveParams.Base, "base", "origin/main", "Base ref for --bump auto, --rewrite-unreleased and --check")
	f.BoolVar(&localeResolveParams.RewriteUnreleased, "rewrite-unreleased", false, "Rename a drifted unreleased top region to the pending version")
	f.BoolVar(&localeResolveParams.Check, "check", false, "Write nothing; fail if regions added by this branch are not the pending version")
	_ = localeResolveCmd.MarkFlagRequired("bump")
}

// warnStaleTags warns when origin has a newer version tag than the local clone,
// which the pending version v was computed from.
func warnStaleTags(cmd *cobra.Command, dir string, v release.Version) {
	tag, ok := release.NewerOriginTag(dir)
	if !ok {
		return
	}
	prefix := "warning: "
	if github.IsGitHubAction() {
		prefix = "::warning::"
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%sorigin has tag %s, newer than any local tag, so pending version %s may be out of date; run: git fetch --tags\n",
		prefix, tag, v)
}

// checkNoRelease handles --check when no commit triggers a release: that is
// fine unless the branch added locale regions, which would then never ship
// under a version.
func checkNoRelease(cmd *cobra.Command, dir, base string) error {
	br, err := locale.BaseRegionsFromGit(dir, base)
	if err != nil {
		return err
	}
	added, err := locale.AddedRegions(dir, locale.Options{BaseRegions: br})
	if err != nil {
		return err
	}
	if len(added) > 0 {
		return fmt.Errorf("this branch adds locale regions but no commit triggers a release, so there is no pending version:\n  %s\nuse a releasing commit type (feat, fix, locale) or drop the new regions",
			strings.Join(added, "\n  "))
	}
	_, _ = fmt.Fprintln(cmd.OutOrStdout(), "no release-triggering commits and no new locale regions")
	return nil
}

var (
	localeCheckDir     string
	localeCheckIgnored []string
)

var localeCheckCmd = &cobra.Command{
	Use:   "check",
	Short: "Check that new locale keys sit under the project-version token region",
	Long: `Fails if any locale .lua file in --dir has a key outside
"--#region @project-version@" that the newest MAJOR.MINOR.PATCH tag reachable
from HEAD does not have. New keys go under the token region; packaging fills
in the version and the release writes it back.

Existing regions, with or without a "v" prefix, stay valid. It needs the full
history and tags.

This replaces "locale resolve --check" for repos that opted into the token
region. Repos that did not keep using "locale resolve".`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		problems, err := locale.CheckToken(localeCheckDir, localeCheckIgnored...)
		if err != nil {
			return err
		}
		if len(problems) > 0 {
			return fmt.Errorf("new locale keys are not under the token region:\n  %s\nmove them under: --#region %s",
				strings.Join(problems, "\n  "), locale.TokenRegion)
		}
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), "all new locale keys are under the token region")
		return nil
	},
}

func init() {
	localeCmd.AddCommand(localeCheckCmd)
	localeCheckCmd.Flags().StringVar(&localeCheckDir, "dir", ".", "Locale directory")
	localeCheckCmd.Flags().StringArrayVar(&localeCheckIgnored, "ignore-deleted", nil, "Deleted enUS.lua that is another file, from the repository root (repeatable)")
}
