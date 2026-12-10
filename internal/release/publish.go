package release

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/github"
)

// ReleaseHost is where releases are published; github.ReleaseAPI is one.
type ReleaseHost interface {
	// FindRelease returns the release of a tag, drafts included, or
	// github.ErrReleaseNotFound.
	FindRelease(tag string) (*github.GitHubRelease, error)
	CreateRelease(payload github.GitHubReleasePayload) (*github.GitHubRelease, error)
	// PublishRelease publishes a draft release.
	PublishRelease(id int) (*github.GitHubRelease, error)
	// AssetContents downloads a release asset.
	AssetContents(id int) ([]byte, error)

	// The rest comments on and labels what a release includes.
	CommitPulls(sha string) ([]github.PullRequest, error)
	// FindIssue returns an issue or pull request, or github.ErrIssueNotFound.
	FindIssue(number int) (*github.Issue, error)
	Comments(number int) ([]github.Comment, error)
	CreateComment(number int, body string) error
	AddLabels(number int, labels []string) error
	LabelExists(name string) (bool, error)
	CreateLabel(name string) error
}

// PublishOptions describes one run of Publish.
type PublishOptions struct {
	// Dir is a directory in the repository to release.
	Dir string
	// Repo is the web location that release notes link into.
	Repo Repo
	// Token authenticates git over https to the origin remote.
	Token string
	// Host is nil when GitHub cannot be asked, which only a dry run allows.
	Host ReleaseHost
	// Date is the date of a new release, as YYYY-MM-DD.
	Date string
	// DryRun describes the release without changing anything.
	DryRun bool
	// Actions adds GitHub Actions annotations to Out.
	Actions bool
	// Output is the GitHub Actions output file, or empty.
	Output string
	// RequiredAssets names the assets Finalize wants attached, in place of an
	// addon's release.json and zips.
	RequiredAssets []string
	Out            io.Writer
}

type publisher struct {
	cfg  Config
	opts PublishOptions
	git  gitRepo
	// branch is the release branch, which is checked out.
	branch string
	head   string
	remote remoteState
	// draftTag is the tag of this run's release while it is still a draft.
	draftTag string
}

// job is what is left to do to complete one release.
type job struct {
	version, tag string
	// commit is the commit to tag. While files is set it is the parent of the
	// release commit that is still to be made.
	commit string
	// files go into a new release commit with message.
	files   []string
	message string
	pushTag bool
	// createRelease is set when GitHub has no release for the tag.
	createRelease bool
	// draft is set when GitHub has a draft release for the tag.
	draft bool
	notes string
}

// Publish releases the commits on the checked-out release branch that follow
// the latest version tag: it records them in a release commit when the config
// asks for one, tags it, creates the GitHub release, and comments on and labels
// the pull requests and issues in it. Work an earlier run
// left unfinished is completed instead, and nothing is ever made twice. With
// github.draft the release is left a draft, and Finalize does the rest. When
// the branch has moved past HEAD, a newer run's commits, nothing is released
// and that is not an error.
func Publish(cfg Config, opts PublishOptions) error {
	p, err := newPublisher(cfg, opts)
	if err != nil {
		return err
	}
	if opts.DryRun {
		p.say("dry run: nothing is committed, pushed or published")
	}
	p.say("branch %s at %.7s", p.branch, p.head)
	j, err := p.decide()
	if err != nil {
		return err
	}
	if j != nil {
		p.describe(*j)
	}
	// A dry run proves the credentials even when there is nothing to release.
	if opts.DryRun {
		p.previewAnnounce(j)
		return p.checkPush()
	}
	if j != nil {
		if err := p.execute(*j); err != nil {
			return err
		}
	}
	return p.reportDraft()
}

func (p *publisher) say(format string, args ...any) {
	_, _ = fmt.Fprintf(p.opts.Out, format+"\n", args...)
}

// checkSupported rejects settings that publishing would otherwise drop.
func checkSupported(cfg Config, opts PublishOptions) error {
	if cfg.GitHub != nil && len(cfg.GitHub.Assets) > 0 {
		return errors.New("github.assets is not supported by release publish yet")
	}
	if cfg.GitHub != nil && opts.Host == nil && !opts.DryRun {
		return errors.New("a GitHub token is required to create the release: set GITHUB_TOKEN")
	}
	if cfg.Git != nil {
		return checkGitConfig(*cfg.Git)
	}
	return nil
}

func newPublisher(cfg Config, opts PublishOptions) (*publisher, error) {
	if err := checkSupported(cfg, opts); err != nil {
		return nil, err
	}
	top, ok, err := RepoTop(opts.Dir)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%q is not in a git repository", opts.Dir)
	}
	g, err := newGitRepo(top, opts.Token)
	if err != nil {
		return nil, err
	}
	p := &publisher{cfg: cfg, opts: opts, git: g}
	if p.branch, p.remote, err = p.checkBranch(); err != nil {
		return nil, err
	}
	if err := p.checkClean(); err != nil {
		return nil, err
	}
	if p.head, err = g.line("rev-parse", "HEAD"); err != nil {
		return nil, err
	}
	return p, p.checkTags()
}

// literalBranches returns the configured branches that are plain names; glob
// patterns select maintenance branches, which are not supported.
func literalBranches(cfg Config) []string {
	var names []string
	for _, b := range cfg.Branches {
		if !strings.ContainsAny(b, "*?[]{}()|!+@") {
			names = append(names, b)
		}
	}
	return names
}

// checkReleaseBranch allows the configured release branch only. With several
// plain names configured, semantic-release would treat all but one as channels,
// so only the remote's default branch is accepted.
func checkReleaseBranch(cfg Config, branch, defaultBranch string) error {
	names := literalBranches(cfg)
	allowed := names
	if len(names) > 1 {
		allowed = nil
		for _, n := range names {
			if n == defaultBranch {
				allowed = []string{n}
			}
		}
	}
	for _, n := range allowed {
		if n == branch {
			return nil
		}
	}
	return fmt.Errorf("refusing to release from %q: the release branch is %s (configured branches: %s; prerelease and maintenance branches are not supported)",
		branch, orNone(strings.Join(allowed, ", ")), orNone(strings.Join(cfg.Branches, ", ")))
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func (p *publisher) checkBranch() (string, remoteState, error) {
	branch, err := p.git.line("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return "", remoteState{}, errors.New("refusing to release from a detached HEAD: check out the release branch")
	}
	remote, err := p.git.remoteState()
	if err != nil {
		return "", remoteState{}, err
	}
	if err := checkReleaseBranch(p.cfg, branch, remote.defaultBranch); err != nil {
		return "", remoteState{}, err
	}
	if remote.branches[branch] == "" {
		return "", remoteState{}, fmt.Errorf("origin has no branch %q", branch)
	}
	return branch, remote, nil
}

// checkClean rejects changes to tracked files other than the release commit's
// assets, which the build is expected to have changed. Untracked files are
// left alone: they cannot reach a release, and workflows check wow-build-tools
// out inside the repository.
func (p *publisher) checkClean() error {
	args := []string{"status", "--porcelain", "--untracked-files=no", "--", "."}
	if p.cfg.Git != nil {
		for _, a := range p.cfg.Git.Assets {
			args = append(args, ":(exclude,glob)"+a)
		}
	}
	out, err := p.git.output(args...)
	if err != nil {
		return err
	}
	if out = strings.TrimRight(out, "\n"); out != "" {
		return fmt.Errorf("refusing to release from a dirty working tree:\n%s", out)
	}
	return nil
}

// checkTags makes sure the local version tags, which versions are computed
// from, are the ones origin has. Once the branch has moved past HEAD, another
// run may have tagged commits that HEAD does not contain; those may be missing.
func (p *publisher) checkTags() error {
	local, err := p.git.localVersionTags()
	if err != nil {
		return err
	}
	moved := p.remote.branches[p.branch] != p.head
	for tag, commit := range p.remote.tags {
		if moved && local[tag] == "" && !p.git.isAncestor(commit, p.head) {
			continue
		}
		if local[tag] != commit {
			return fmt.Errorf("tag %s differs between origin and this clone; run: git fetch --tags --force origin", tag)
		}
	}
	for tag := range local {
		if p.remote.tags[tag] == "" {
			return fmt.Errorf("tag %s exists only in this clone; push it or delete it first", tag)
		}
	}
	return nil
}

// decide works out the one release to complete, or nil when there is nothing to
// do.
func (p *publisher) decide() (*job, error) {
	tip := p.remote.branches[p.branch]
	if tip != p.head {
		return p.decideBehind(tip)
	}
	return p.decideAtTip()
}

func (p *publisher) decideAtTip() (*job, error) {
	tag, version, err := latestMergedTag(p.git.dir, p.head)
	if err != nil {
		return nil, err
	}
	pending, err := p.findPending(tag, p.head)
	if err != nil {
		return nil, err
	}
	if pending != nil {
		p.say("found the release commit of %s without its tag; finishing that release", pending.tag)
		if pending.commit != p.head {
			p.say("commits after it are left for the next run")
		}
		return pending, p.lookUpRelease(pending)
	}
	if tag != "" {
		j, err := p.unfinishedTag(tag, version)
		if err != nil || j != nil {
			return j, err
		}
	}
	return p.decideNew()
}

// unfinishedTag returns the job to create the GitHub release that the latest
// tag lacks, or nil when it has one. With commits after the tag it fails: that
// release has to be completed first, or its notes would be lost.
func (p *publisher) unfinishedTag(tag string, version Version) (*job, error) {
	commit := p.remote.tags[tag]
	j := &job{version: version.String(), tag: tag, commit: commit}
	if err := p.lookUpRelease(j); err != nil {
		return nil, err
	}
	if !j.createRelease {
		p.noteDraft(*j)
		return nil, nil
	}
	if commit != p.head {
		return nil, fmt.Errorf("tag %s has no GitHub release and %s has moved past it; re-run the release run that tagged it, or create the release on GitHub, then run this again", tag, p.branch)
	}
	p.say("tag %s has no GitHub release yet; finishing that release", tag)
	return j, p.addNotes(j)
}

func (p *publisher) decideNew() (*job, error) {
	plan, err := PlanRange(p.cfg, p.git.dir, "", p.head)
	if err != nil {
		return nil, err
	}
	if plan.Next == "" {
		p.say("no release: none of the %d commits in %s triggers one", plan.CommitCount(), rangeName(plan.From, p.branch))
		return nil, nil
	}
	j := &job{version: plan.Next, tag: "v" + plan.Next, commit: p.head, pushTag: true}
	if err := p.checkUnused(j); err != nil {
		return nil, err
	}
	p.say("releasing %s (%s), triggered by:", plan.Next, bumpReason(plan))
	for _, t := range plan.Triggers {
		header, _, _ := strings.Cut(t.Entry.Message, "\n")
		p.say("  %-5s  %.7s  %s", t.Bump, t.Entry.Hash, header)
	}
	j.notes = p.renderNotes(plan.Entries, plan.PreviousTag, j.tag, j.version, p.opts.Date)
	return j, p.addCommit(j, plan)
}

func rangeName(from, to string) string {
	if from == "" {
		return "the history of " + to
	}
	return from + ".." + to
}

func bumpReason(plan RangePlan) string {
	if plan.PreviousTag == "" {
		return "first release"
	}
	return plan.Bump + " bump from " + plan.PreviousTag
}

// checkUnused rejects a new version that already has a tag or a release.
func (p *publisher) checkUnused(j *job) error {
	for _, tag := range []string{j.tag, j.version} {
		if p.remote.tags[tag] != "" {
			return fmt.Errorf("tag %s already exists, on a commit that %s does not contain", tag, p.branch)
		}
	}
	if err := p.lookUpRelease(j); err != nil {
		return err
	}
	if p.cfg.GitHub != nil && p.opts.Host != nil && !j.createRelease {
		return fmt.Errorf("GitHub already has a release %s although the tag does not exist; delete it or create the tag", j.tag)
	}
	return nil
}

// lookUpRelease sets j.createRelease and j.draft. Without github.draft a draft
// is an error: it would not have announced the release, and creating another
// would duplicate it.
func (p *publisher) lookUpRelease(j *job) error {
	if p.cfg.GitHub == nil {
		return nil
	}
	if p.opts.Host == nil {
		p.say("GitHub is not asked about release %s: no token", j.tag)
		j.createRelease = j.pushTag
		return nil
	}
	found, err := p.opts.Host.FindRelease(j.tag)
	if errors.Is(err, github.ErrReleaseNotFound) {
		j.createRelease = true
		return nil
	}
	if err != nil {
		return fmt.Errorf("looking for the GitHub release %s: %w", j.tag, err)
	}
	j.draft = found.Draft
	if found.Draft && !p.cfg.DraftReleases() {
		return fmt.Errorf("GitHub has a draft release for %s; publish or delete it, then run this again", j.tag)
	}
	return nil
}

func (p *publisher) renderNotes(entries []Entry, previousTag, tag, version, date string) string {
	return RenderNotes(p.cfg, entries, NotesOptions{
		Version: version, PreviousTag: previousTag, CurrentTag: tag, Repo: p.opts.Repo, Date: date,
	})
}

func (p *publisher) describe(j job) {
	would := ""
	if p.opts.DryRun {
		would = "would "
	}
	target := fmt.Sprintf("%.7s", j.commit)
	if len(j.files) > 0 {
		target = "the release commit"
		p.say("%scommit on top of %.7s, as %s:", would, j.commit, p.git.author())
		p.say("%s", indent(j.message))
		for _, f := range j.files {
			p.say("  file: %s", f)
		}
	} else if p.cfg.Git != nil && j.pushTag {
		p.say("no release commit: none of the git.assets (%s) has changed", strings.Join(p.cfg.Git.Assets, ", "))
	}
	if j.pushTag {
		p.say("%spush to origin, atomically: %s", would, strings.Join(p.refspecs(j, target), " and "))
	} else {
		p.say("tag %s is already on origin", j.tag)
	}
	p.describeRelease(j, would, target)
}

func (p *publisher) describeRelease(j job, would, target string) {
	switch {
	case p.cfg.GitHub == nil:
		p.say("no GitHub release: the config has no github section")
	case !j.createRelease:
		p.say("GitHub release %s already exists", j.tag)
	default:
		p.say("%screate the GitHub release: tag_name %s, name %s, target_commitish %s, draft %t, prerelease false; tag on %s",
			would, j.tag, j.tag, p.branch, p.cfg.DraftReleases(), target)
		p.say("release notes:")
		p.say("%s", indent(j.notes))
	}
}

func indent(text string) string {
	return "  | " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n  | ")
}

// refspecs lists what a job pushes, naming the commit to be tagged target.
func (p *publisher) refspecs(j job, target string) []string {
	var specs []string
	if len(j.files) > 0 {
		specs = append(specs, target+":refs/heads/"+p.branch)
	}
	return append(specs, target+":refs/tags/"+j.tag)
}

// checkPush asks origin whether a push would be accepted, without pushing.
func (p *publisher) checkPush() error {
	if _, err := p.git.output("push", "--dry-run", "--no-verify", "origin", "HEAD:refs/heads/"+p.branch); err != nil {
		if p.remote.branches[p.branch] != p.head {
			p.say("push access not checked: HEAD is behind origin")
			return nil
		}
		return fmt.Errorf("origin would not accept a push to %s: %w", p.branch, err)
	}
	p.say("push access to origin: ok")
	return nil
}

func (p *publisher) execute(j job) error {
	if j.pushTag {
		if err := p.push(&j); err != nil {
			return p.afterRejectedPush(j, err)
		}
	}
	url := ""
	if j.createRelease {
		var err error
		if url, err = p.createRelease(j); err != nil {
			return fmt.Errorf("tag %s is on origin but its GitHub release is not made; run this again to finish: %w", j.tag, err)
		}
	}
	p.complete(j, url)
	return nil
}

// push sends the release commit, if any, and the tag in one atomic push, so
// that a failure leaves neither on origin and nothing changed locally.
func (p *publisher) push(j *job) error {
	parent := j.commit
	if len(j.files) > 0 {
		commit, err := p.git.commitFiles(parent, j.files, j.message)
		if err != nil {
			return fmt.Errorf("making the release commit: %w", err)
		}
		j.commit = commit
	}
	args := append([]string{"push", "--atomic", "origin"}, p.refspecs(*j, j.commit)...)
	if _, err := p.git.output(args...); err != nil {
		return fmt.Errorf("pushing %s: %w", j.tag, err)
	}
	p.say("pushed %s on %.7s", j.tag, j.commit)
	// The release is on origin now, so failing to mirror it here must not stop
	// the GitHub release.
	if err := p.git.mirror(p.branch, parent, j.commit, j.tag, j.files); err != nil {
		p.say("warning: this clone was not updated: %v", err)
	}
	return nil
}

// releaseURL is the web page of the release of tag.
func (p *publisher) releaseURL(tag string) string {
	return p.opts.Repo.url(p.opts.Repo.Owner, p.opts.Repo.Name, "releases", "tag", tag)
}

// createRelease creates the GitHub release and returns its web page.
func (p *publisher) createRelease(j job) (string, error) {
	created, err := p.opts.Host.CreateRelease(github.GitHubReleasePayload{
		TagName: j.tag, TargetCommitish: p.branch, Name: j.tag, Body: j.notes,
		Draft: p.cfg.DraftReleases(),
	})
	if err != nil {
		// The release may exist all the same: the answer was lost, or another
		// run made it first.
		found, findErr := p.opts.Host.FindRelease(j.tag)
		if findErr != nil || found.Draft && !p.cfg.DraftReleases() {
			return "", err
		}
		created = found
	}
	verb := "published"
	if created.Draft {
		verb = "drafted"
	}
	p.say("%s GitHub release %s %s", verb, j.tag, created.HtmlUrl)
	return cmp.Or(created.HtmlUrl, p.releaseURL(j.tag)), nil
}
