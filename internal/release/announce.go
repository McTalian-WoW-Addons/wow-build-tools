package release

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/github"
)

// This file does what @semantic-release/github does after a release: comment on
// and label the pull requests and issues in it. The release exists by then, so
// nothing here fails the run; problems are warnings.

// releasedItem is a pull request or issue that a release includes or resolves.
type releasedItem struct {
	number int
	pr     bool
	labels []github.Label
}

func (i releasedItem) String() string {
	if i.pr {
		return fmt.Sprintf("PR #%d", i.number)
	}
	return fmt.Sprintf("issue #%d", i.number)
}

func (i releasedItem) hasLabel(name string) bool {
	return slices.ContainsFunc(i.labels, func(l github.Label) bool { return strings.EqualFold(l.Name, name) })
}

// missing returns the labels the item does not have yet.
func (i releasedItem) missing(labels []string) []string {
	return slices.DeleteFunc(slices.Clone(labels), i.hasLabel)
}

// commentMarker is hidden in a comment, so that a release is announced once.
func commentMarker(tag string) string { return fmt.Sprintf("<!-- wbt:released %s -->", tag) }

// warn reports a problem that does not fail the release.
func (p *publisher) warn(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if p.opts.Actions {
		p.say("::warning::%s", strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(message))
		return
	}
	p.say("warning: %s", message)
}

// announce comments on and labels what the release of j includes. In a dry run
// it only lists what it would do.
func (p *publisher) announce(j job, releaseURL string) {
	cfg := *p.cfg.GitHub
	labels := cfg.releasedLabels()
	if !cfg.commentsOn() && len(labels) == 0 {
		return
	}
	if p.opts.Host == nil {
		p.say("released pull requests and issues are not looked up: no token")
		return
	}
	values := commentValues{version: j.version, tag: j.tag, branch: p.branch, url: releaseURL}
	items, err := p.releasedItems(j, &values.previousTag)
	if err != nil {
		p.warn("released pull requests and issues are not updated: %v", err)
		return
	}
	if len(items) == 0 {
		p.say("no released pull requests or issues to update")
		return
	}
	p.ensureLabels(items, labels)
	for _, item := range items {
		if cfg.commentsOn() {
			values.number = item.number
			p.comment(item, j.tag, cfg.successComment(item.pr, values))
		}
		p.label(item, labels)
	}
}

// releasedCommits returns the commits of the release of j, merges included, and
// its release commit left out. It also sets previousTag.
func (p *publisher) releasedCommits(j job, previousTag *string) ([]commit, error) {
	version, err := ParseVersion(j.version)
	if err != nil {
		return nil, err
	}
	if *previousTag, err = p.git.tagBelow(j.commit, version); err != nil {
		return nil, err
	}
	commits, err := logCommits(p.git.dir, *previousTag, j.commit)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(commits, func(c commit) bool {
		_, release := p.releaseSubject(c.hash)
		return release && c.hash == j.commit
	}), nil
}

// releasedItems returns the merged pull requests of the released commits, then
// the issues that those commits and pull requests close.
func (p *publisher) releasedItems(j job, previousTag *string) ([]releasedItem, error) {
	commits, err := p.releasedCommits(j, previousTag)
	if err != nil {
		return nil, err
	}
	var items []releasedItem
	seen := map[int]bool{}
	var closed []int
	for _, c := range commits {
		closed = append(closed, p.closedBy(c.message)...)
		for _, pr := range p.mergedPulls(c.hash) {
			if !seen[pr.Number] {
				seen[pr.Number] = true
				items = append(items, releasedItem{number: pr.Number, pr: true, labels: pr.Labels})
				closed = append(closed, p.closedBy(pr.Body)...)
			}
		}
	}
	slices.Sort(closed)
	for _, number := range slices.Compact(closed) {
		if seen[number] {
			continue
		}
		if item, ok := p.findItem(number); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

// mergedPulls returns the merged pull requests of this repository that are
// associated with a commit.
func (p *publisher) mergedPulls(sha string) []github.PullRequest {
	pulls, err := p.opts.Host.CommitPulls(sha)
	if err != nil {
		p.warn("pull requests of commit %.7s are not known: %v", sha, err)
		return nil
	}
	slug := p.opts.Repo.Owner + "/" + p.opts.Repo.Name
	return slices.DeleteFunc(pulls, func(pr github.PullRequest) bool {
		return pr.MergedAt == "" || !strings.EqualFold(pr.Base.Repo.FullName, slug)
	})
}

// closedBy returns the numbers of this repository's issues that text closes.
func (p *publisher) closedBy(text string) []int {
	var numbers []int
	for _, r := range closingReferences(text) {
		own := r.owner == "" && r.repo == "" ||
			strings.EqualFold(r.owner, p.opts.Repo.Owner) && strings.EqualFold(r.repo, p.opts.Repo.Name)
		if n, err := strconv.Atoi(r.issue); own && err == nil && n > 0 {
			numbers = append(numbers, n)
		}
	}
	return numbers
}

// findItem looks up a closed number. A pull request that was never merged is
// not part of any release.
func (p *publisher) findItem(number int) (releasedItem, bool) {
	issue, err := p.opts.Host.FindIssue(number)
	switch {
	case errors.Is(err, github.ErrIssueNotFound):
		p.say("#%d is referenced but does not exist; skipped", number)
	case err != nil:
		p.warn("#%d is not updated: %v", number, err)
	case issue.PullRequest != nil && issue.PullRequest.MergedAt == "":
		p.say("PR #%d is referenced but not merged; skipped", number)
	default:
		return releasedItem{number: number, pr: issue.PullRequest != nil, labels: issue.Labels}, true
	}
	return releasedItem{}, false
}

func (p *publisher) comment(item releasedItem, tag, body string) {
	marker := commentMarker(tag)
	comments, err := p.opts.Host.Comments(item.number)
	if err != nil {
		// Commenting blind could repeat a comment.
		p.warn("no comment on %s: reading its comments: %v", item, err)
		return
	}
	if slices.ContainsFunc(comments, func(c github.Comment) bool { return strings.Contains(c.Body, marker) }) {
		p.say("%s already has the comment on %s", item, tag)
		return
	}
	if p.opts.DryRun {
		p.say("would comment on %s", item)
		return
	}
	if err := p.opts.Host.CreateComment(item.number, body+"\n\n"+marker); err != nil {
		p.warn("no comment on %s: %v", item, err)
		return
	}
	p.say("commented on %s", item)
}

// ensureLabels creates the labels that some item is about to get and the
// repository does not have.
func (p *publisher) ensureLabels(items []releasedItem, labels []string) {
	for _, name := range labels {
		if !slices.ContainsFunc(items, func(i releasedItem) bool { return !i.hasLabel(name) }) {
			continue
		}
		if err := p.ensureLabel(name); err != nil {
			p.warn("label %q is not created: %v", name, err)
		}
	}
}

func (p *publisher) ensureLabel(name string) error {
	exists, err := p.opts.Host.LabelExists(name)
	if err != nil || exists {
		return err
	}
	if p.opts.DryRun {
		p.say("would create the label %q", name)
		return nil
	}
	if err := p.opts.Host.CreateLabel(name); err != nil {
		return err
	}
	p.say("created the label %q", name)
	return nil
}

func (p *publisher) label(item releasedItem, labels []string) {
	missing := item.missing(labels)
	if len(missing) == 0 {
		return
	}
	names := strings.Join(missing, ", ")
	if p.opts.DryRun {
		p.say("would label %s: %s", item, names)
		return
	}
	if err := p.opts.Host.AddLabels(item.number, missing); err != nil {
		p.warn("%s is not labelled %s: %v", item, names, err)
		return
	}
	p.say("labelled %s: %s", item, names)
}
