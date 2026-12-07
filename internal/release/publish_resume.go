package release

import (
	"fmt"
	"strings"
)

// decideBehind handles a HEAD that is not the tip of the release branch. When
// the branch has moved past it, that is either a re-run of a failed release run,
// whose release is completed, or a run overtaken by newer commits, which
// releases nothing. A HEAD the branch does not contain is refused.
func (p *publisher) decideBehind(tip string) (*job, error) {
	if err := p.git.ensureCommit(p.branch, tip); err != nil {
		return nil, err
	}
	refusal := fmt.Errorf("refusing to release: HEAD %.7s is not the tip of origin/%s (%.7s)", p.head, p.branch, tip)
	if !p.git.isAncestor(p.head, tip) {
		return nil, fmt.Errorf("%w, and the branch does not contain it", refusal)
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
		return nil, p.moved(tip)
	}
	return p.finishBehind(j, tip, refusal)
}

// moved reports that the branch has moved past HEAD, so this run releases
// nothing. A tagged release that is still missing from GitHub is an error all
// the same: it must not pass unnoticed.
func (p *publisher) moved(tip string) error {
	if err := p.checkUnfinished(tip); err != nil {
		return err
	}
	message := fmt.Sprintf("nothing released: origin/%s (%.7s) has moved past HEAD (%.7s); the next run releases the newer commits", p.branch, tip, p.head)
	p.say("%s", message)
	if p.opts.Actions {
		p.say("::notice::%s", message)
	}
	return nil
}

// checkUnfinished fails when the latest release tagged on the branch has no
// GitHub release.
func (p *publisher) checkUnfinished(tip string) error {
	tag := p.latestOriginTag(tip)
	if tag == "" || p.opts.Host == nil {
		return nil
	}
	j := &job{tag: tag}
	if err := p.lookUpRelease(j); err != nil || !j.createRelease {
		return err
	}
	return fmt.Errorf("tag %s on %s has no GitHub release and this run cannot finish it; re-run the release run that tagged it, or create the release on GitHub", tag, p.branch)
}

// latestOriginTag returns the highest version tag that origin has on the
// history of commit, or "". This clone may not have the newest tags.
func (p *publisher) latestOriginTag(commit string) string {
	var tag string
	var best Version
	for name, hash := range p.remote.tags {
		v, err := ParseVersion(name)
		if err == nil && (tag == "" || best.less(v)) && p.git.isAncestor(hash, commit) {
			tag, best = name, v
		}
	}
	return tag
}

// afterRejectedPush turns the failure to push a release commit into the "moved"
// outcome when the branch gained commits during the run. The push is atomic, so
// nothing was released.
func (p *publisher) afterRejectedPush(j job, pushErr error) error {
	if len(j.files) == 0 {
		return pushErr
	}
	remote, err := p.git.remoteState()
	if err != nil {
		return pushErr
	}
	tip := remote.branches[p.branch]
	if tip == "" || tip == p.head || remote.tags[j.tag] != "" {
		return pushErr
	}
	if p.git.ensureCommit(p.branch, tip) != nil || !p.git.isAncestor(p.head, tip) {
		return pushErr
	}
	p.remote = remote
	return p.moved(tip)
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
		return nil, p.nothingLeft(*j, tip)
	}
	// A re-run of an old run must not publish behind a newer release.
	if latest := p.latestOriginTag(tip); isNewer(latest, j.version) {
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

// nothingLeft ends a run behind the tip whose release is already made. A draft
// is still this run's to hand on, unless a newer release has overtaken it.
func (p *publisher) nothingLeft(j job, tip string) error {
	switch {
	case !j.draft:
		p.sayNothingLeft(j.tag)
	case isNewer(p.latestOriginTag(tip), j.version):
		p.warn("release %s is still a draft and a newer release exists; finalize or delete it by hand", j.tag)
	default:
		p.draftTag = j.tag
		return nil
	}
	return p.moved(tip)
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
