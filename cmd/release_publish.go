package cmd

import (
	"cmp"
	"fmt"
	"os"
	"time"

	"github.com/McTalian/wow-build-tools/internal/github"
	"github.com/McTalian/wow-build-tools/internal/release"
	"github.com/spf13/cobra"
)

type releasePublishArgs struct {
	Dir     string
	RepoURL string
	DryRun  bool
}

var releasePublishParams releasePublishArgs

var releasePublishCmd = &cobra.Command{
	Use:   "publish",
	Short: "Tag the next version and create its GitHub release",
	Long: `Releases the commits on the checked-out release branch that follow the latest
version tag, computing the version and notes as "release next" and "release
notes" do. When none of them triggers a release it says so and succeeds.

Steps, in order:
  1. When the release config has a git section, commit its changed assets with
     its message.
  2. Push that commit and the v<version> tag to origin in one atomic push.
  3. Create the GitHub release with the notes, published at once. With
     github.draft: true in the release config it stays a draft, step 4 is left
     to "release finalize", and the tag is written to the draft-tag step
     output in GitHub Actions. While the latest tag's release is still a draft,
     a run with nothing new to release writes that tag, so that it is finished.
  4. Comment once on each pull request in the release and each issue they or
     the commits close, and label it "released" (github.successComment and
     github.releasedLabels in the release config). A failure here only warns.
     The token needs write access to issues and pull requests.

Run it again after a failure: it finishes a release that has a commit but no
tag, or a tag but no GitHub release, and never makes any of them twice.

When the branch on origin has moved past HEAD it releases nothing, says so (as
a notice in GitHub Actions) and succeeds, leaving the newer commits to the next
run. A re-run of a failed run still finishes its release.

It refuses to run from a branch other than the configured release branch, from
a HEAD that the branch on origin does not contain, or with changes to tracked
files other than the git assets. github.assets is not supported yet.

GITHUB_TOKEN (or GH_TOKEN) creates the release and, for an https origin,
authenticates git. GITHUB_API_URL overrides the API address. A dry run works
without a token but cannot then check GitHub's releases.`,
	Args:              cobra.NoArgs,
	PersistentPreRunE: releasePreRunE,
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		p := releasePublishParams
		cfg, err := release.LoadConfig(p.Dir)
		if err != nil {
			return err
		}
		opts, err := publishOptions(p)
		if err != nil {
			return err
		}
		opts.Out = cmd.OutOrStdout()
		return release.Publish(cfg, opts)
	},
}

func publishOptions(p releasePublishArgs) (opts release.PublishOptions, err error) {
	opts = release.PublishOptions{
		Dir:     p.Dir,
		Token:   cmp.Or(os.Getenv("GITHUB_TOKEN"), os.Getenv("GH_TOKEN")),
		Date:    time.Now().UTC().Format(time.DateOnly),
		DryRun:  p.DryRun,
		Actions: github.IsGitHubAction(),
		Output:  os.Getenv("GITHUB_OUTPUT"),
	}
	if p.RepoURL != "" {
		opts.Repo, err = release.ParseRepo(p.RepoURL)
	} else {
		opts.Repo, err = release.OriginRepo(p.Dir)
	}
	if err != nil {
		return opts, fmt.Errorf("finding the GitHub repository (see --repo-url): %w", err)
	}
	if opts.Token != "" {
		opts.Host = github.ReleaseAPI{
			BaseURL: os.Getenv("GITHUB_API_URL"),
			Token:   opts.Token,
			Slug:    opts.Repo.Owner + "/" + opts.Repo.Name,
		}
	}
	return opts, nil
}

func init() {
	releaseCmd.AddCommand(releasePublishCmd)
	f := releasePublishCmd.Flags()
	f.StringVar(&releasePublishParams.Dir, "dir", ".", "Directory in the git repository to release")
	f.StringVar(&releasePublishParams.RepoURL, "repo-url", "", "Repository URL to release to and link to (default: the origin remote)")
	f.BoolVar(&releasePublishParams.DryRun, "dry-run", false, "Print what would be released without changing anything")
}
