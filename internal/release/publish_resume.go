package release

import (
	"fmt"
	"strings"
)

// decideBehind handles a HEAD that is no longer the tip of the release branch.
// That is how a re-run of a failed release run looks, so the release that run
// started is completed; anything else is refused.
func (p *publisher) decideBehind(tip string) (*job, error) {
	if err := p.git.ensureCommit(p.branch, tip); err != nil {
		return nil, err
	}
	refusal := fmt.Errorf("refusing to release: HEAD %.7s is not the tip of origin/%s (%.7s)", p.head, p.branch, tip)
	if !p.git.isAncestor(p.head, tip) {
		return nil, refusal
	}
	child, err := p.git.firstChild(p.head, tip)
	if err != nil {
		return nil, err
	}
	j, err := p.pendingAt(child)
	if err != nil {
		return nil, err
	}
	if j == nil {
		j = p.taggedRelease(p.head, child)
	}
	if j == nil {
		return nil, refusal
	}
	return p.finishBehind(j, tip, refusal)
}

// taggedRelease returns the release already tagged on head, or on the release
// commit that follows it, or nil.
func (p *publisher) taggedRelease(head, child string) *job {
	if tag, version := p.remote.versionTagAt(child); tag != "" {
		if got, ok := p.releaseSubject(child); ok && got == version.String() {
			return &job{version: got, tag: tag, commit: child}
		}
	}
	if tag, version := p.remote.versionTagAt(head); tag != "" {
		return &job{version: version.String(), tag: tag, commit: head}
	}
	return nil
}

func (p *publisher) finishBehind(j *job, tip string, refusal error) (*job, error) {
	if err := p.lookUpRelease(j); err != nil {
		return nil, err
	}
	if !j.pushTag && !j.createRelease {
		p.sayNothingLeft(j.tag)
		return nil, nil
	}
	// A re-run of an old run must not publish behind a newer release.
	latest, _, err := latestMergedTag(p.git.dir, tip)
	if err != nil {
		return nil, err
	}
	if isNewer(latest, j.version) {
		return nil, fmt.Errorf("%w; release %s is unfinished but %s is newer, so finish it by hand", refusal, j.tag, latest)
	}
	p.say("HEAD is behind origin/%s; finishing the unfinished release %s", p.branch, j.tag)
	if j.notes != "" {
		return j, nil
	}
	return j, p.addNotes(j)
}

func (p *publisher) sayNothingLeft(tag string) {
	if p.cfg.GitHub != nil && p.opts.Host == nil {
		p.say("tag %s is already on origin", tag)
		return
	}
	p.say("release %s is already complete; nothing to do", tag)
}

// isNewer reports whether tag is a higher version than version.
func isNewer(tag, version string) bool {
	a, errA := ParseVersion(tag)
	b, errB := ParseVersion(version)
	return errA == nil && errB == nil && b.less(a)
}

// findPending returns the job to tag a release commit in after..to that has no
// tag yet, or nil.
func (p *publisher) findPending(after, to string) (*job, error) {
	if p.cfg.Git == nil {
		return nil, nil
	}
	commits, err := rangeCommits(p.git.dir, after, to)
	if err != nil {
		return nil, err
	}
	for _, c := range commits {
		j, err := p.pendingAt(c.hash)
		if err != nil || j != nil {
			return j, err
		}
	}
	return nil, nil
}

// releaseSubject returns the version that a commit records, when it looks like
// a release commit: its header follows git.message and it changes nothing but
// git.assets.
func (p *publisher) releaseSubject(commit string) (string, bool) {
	if p.cfg.Git == nil {
		return "", false
	}
	subject, err := p.git.line("log", "-1", "--format=%s", commit, "--")
	if err != nil {
		return "", false
	}
	m := releaseSubjectRe(p.cfg.Git.Message).FindStringSubmatch(subject)
	if m == nil || !p.git.onlyChanges(commit, p.cfg.Git.Assets) {
		return "", false
	}
	return m[1], true
}

// pendingAt returns the job to tag commit when it is a release commit that has
// no tag, or nil.
func (p *publisher) pendingAt(commit string) (*job, error) {
	if commit == "" {
		return nil, nil
	}
	version, ok := p.releaseSubject(commit)
	if !ok || p.remote.tags["v"+version] != "" || p.remote.tags[version] != "" {
		return nil, nil
	}
	plan, err := PlanRange(p.cfg, p.git.dir, "", commit+"^")
	if err != nil {
		return nil, err
	}
	if plan.Next != version {
		return nil, fmt.Errorf("commit %.7s records release %s, which has no tag, but the commits before it call for %q; tag or revert it by hand", commit, version, strings.TrimSpace(plan.Next))
	}
	j := &job{version: version, tag: "v" + version, commit: commit, pushTag: true}
	return j, p.addNotes(j)
}

// addNotes renders the notes of a release whose commit already exists, dated by
// that commit.
func (p *publisher) addNotes(j *job) error {
	version, err := ParseVersion(j.version)
	if err != nil {
		return err
	}
	previous, err := p.git.tagBelow(j.commit, version)
	if err != nil {
		return err
	}
	commits, err := rangeCommits(p.git.dir, previous, j.commit)
	if err != nil {
		return err
	}
	date, err := CommitDate(p.git.dir, j.commit)
	if err != nil {
		return err
	}
	plan, _ := planCommits(p.cfg, commits)
	j.notes = p.renderNotes(plan.Entries, previous, j.tag, j.version, date)
	return nil
}
