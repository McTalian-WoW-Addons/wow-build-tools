package release

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/McTalian/wow-build-tools/internal/github"
)

// releaseMetadataAsset is the file that lists an addon release's zips.
const releaseMetadataAsset = "release.json"

// Finalize publishes the draft release of tag, once its assets are attached,
// and then comments on and labels what it includes. Running it again adds
// nothing. It reads the history of tag from the repository in opts.Dir, which
// does not need to have any branch checked out.
func Finalize(cfg Config, tag string, opts PublishOptions) error {
	p, j, err := newFinalizer(cfg, tag, opts)
	if err != nil {
		return err
	}
	found, err := opts.Host.FindRelease(tag)
	if err != nil {
		return fmt.Errorf("looking for the GitHub release %s: %w", tag, err)
	}
	p.branch = found.TargetCommitish
	url := found.HtmlUrl
	if found.Draft {
		if url, err = p.publishDraft(*found); err != nil {
			return err
		}
	} else {
		p.say("GitHub release %s is already published", tag)
	}
	p.announce(j, url)
	return nil
}

func checkFinalize(cfg Config, opts PublishOptions) error {
	// Without this, finalizing an older release would announce it again.
	if !cfg.DraftReleases() {
		return errors.New("release finalize needs github.draft: true in " + ConfigFileName)
	}
	if opts.Host == nil {
		return errors.New("a GitHub token is required: set GITHUB_TOKEN")
	}
	return nil
}

// newFinalizer checks that this clone has what announcing tag needs, before
// anything is published.
func newFinalizer(cfg Config, tag string, opts PublishOptions) (*publisher, job, error) {
	if err := checkFinalize(cfg, opts); err != nil {
		return nil, job{}, err
	}
	version, err := ParseVersion(tag)
	if err != nil {
		return nil, job{}, err
	}
	g, err := openCompleteRepo(opts)
	if err != nil {
		return nil, job{}, err
	}
	commit, err := g.pushedTag(tag)
	if err != nil {
		return nil, job{}, err
	}
	return &publisher{cfg: cfg, opts: opts, git: g}, job{version: version.String(), tag: tag, commit: commit}, nil
}

func openCompleteRepo(opts PublishOptions) (gitRepo, error) {
	top, ok, err := RepoTop(opts.Dir)
	if err != nil {
		return gitRepo{}, err
	}
	if !ok {
		return gitRepo{}, fmt.Errorf("%q is not in a git repository", opts.Dir)
	}
	g, err := newGitRepo(top, opts.Token)
	if err != nil {
		return gitRepo{}, err
	}
	shallow, err := g.line("rev-parse", "--is-shallow-repository")
	if err != nil {
		return gitRepo{}, err
	}
	if shallow == "true" {
		return gitRepo{}, errors.New("this clone is shallow; fetch the whole history first (fetch-depth: 0)")
	}
	return g, nil
}

// pushedTag returns the commit of a tag that origin and this clone agree on.
// Publishing a draft whose tag is gone would make GitHub create it anew.
func (g gitRepo) pushedTag(tag string) (string, error) {
	remote, err := g.remoteState()
	if err != nil {
		return "", err
	}
	commit := remote.tags[tag]
	if commit == "" {
		return "", fmt.Errorf("origin has no tag %s", tag)
	}
	local, err := g.localVersionTags()
	if err != nil {
		return "", err
	}
	// A missing earlier tag would stretch the release back over older ones,
	// and their pull requests would be announced again.
	for name, hash := range remote.tags {
		if local[name] != hash && (name == tag || g.isAncestor(hash, commit)) {
			return "", fmt.Errorf("tag %s differs between origin and this clone; run: git fetch --tags --force origin", name)
		}
	}
	return commit, nil
}

// publishDraft publishes a draft that has its assets and returns its web page.
func (p *publisher) publishDraft(draft github.GitHubRelease) (string, error) {
	if err := p.checkAssets(draft); err != nil {
		return "", fmt.Errorf("release %s stays a draft: %w", draft.TagName, err)
	}
	if p.opts.DryRun {
		p.say("would publish the draft release %s", draft.TagName)
		return p.releaseURL(draft.TagName), nil
	}
	published, err := p.opts.Host.PublishRelease(draft.Id)
	if err != nil {
		return "", fmt.Errorf("publishing release %s: %w", draft.TagName, err)
	}
	p.say("published GitHub release %s %s", draft.TagName, published.HtmlUrl)
	return published.HtmlUrl, nil
}

// checkAssets requires the named assets, or else what an addon upload
// attaches, and that every asset is fully uploaded.
func (p *publisher) checkAssets(release github.GitHubRelease) error {
	attached := map[string]int{}
	for _, a := range release.Assets {
		if a.State != "uploaded" {
			return fmt.Errorf("asset %s is not fully uploaded (state %q)", a.Name, a.State)
		}
		attached[a.Name] = a.Id
	}
	if len(p.opts.RequiredAssets) > 0 {
		return requireAssets(attached, p.opts.RequiredAssets)
	}
	return p.checkAddonAssets(attached)
}

func requireAssets(attached map[string]int, names []string) error {
	for _, name := range names {
		if _, ok := attached[name]; !ok {
			return fmt.Errorf("%s is not attached", name)
		}
	}
	return nil
}

// checkAddonAssets requires release.json and every zip it lists.
func (p *publisher) checkAddonAssets(attached map[string]int) error {
	id, ok := attached[releaseMetadataAsset]
	if !ok {
		return fmt.Errorf("%s is not attached", releaseMetadataAsset)
	}
	zips, err := p.listedZips(id)
	if err != nil {
		return fmt.Errorf("reading %s: %w", releaseMetadataAsset, err)
	}
	for _, name := range zips {
		if _, ok := attached[name]; !ok {
			return fmt.Errorf("%s lists %s, which is not attached", releaseMetadataAsset, name)
		}
	}
	return nil
}

// listedZips returns the files that the release.json asset with id lists.
func (p *publisher) listedZips(id int) ([]string, error) {
	data, err := p.opts.Host.AssetContents(id)
	if err != nil {
		return nil, err
	}
	var metadata struct {
		Releases []struct {
			Filename string `json:"filename"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(data, &metadata); err != nil {
		return nil, err
	}
	if len(metadata.Releases) == 0 {
		return nil, errors.New("it lists no zip")
	}
	var names []string
	for _, r := range metadata.Releases {
		names = append(names, r.Filename)
	}
	return names, nil
}
