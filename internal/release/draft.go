package release

import (
	"fmt"
	"os"
)

// This file holds what publishing does differently with github.draft: the
// release is left for Finalize to publish.

// previewAnnounce lists, in a dry run, what would follow the release of j.
func (p *publisher) previewAnnounce(j *job) {
	if p.draftTag != "" {
		p.say("release %s is waiting as a draft", p.draftTag)
	}
	if j == nil || !j.createRelease {
		return
	}
	if p.cfg.DraftReleases() {
		p.say("released pull requests and issues are left to release finalize")
		return
	}
	p.announce(*j, p.releaseURL(j.tag))
}

// complete ends a run that made the release of j.
func (p *publisher) complete(j job, releaseURL string) {
	if p.cfg.DraftReleases() {
		if j.createRelease || j.draft {
			p.handOn(j.tag)
		}
		return
	}
	p.say("release %s is complete", j.tag)
	if j.createRelease {
		p.announce(j, releaseURL)
	}
}

// handOn makes tag the draft of this run, in place of an older one.
func (p *publisher) handOn(tag string) {
	if p.draftTag != "" && p.draftTag != tag {
		p.warn("release %s is still a draft and %s supersedes it; delete it, as publishing it now would upload the older version after the newer one", p.draftTag, tag)
	}
	p.draftTag = tag
}

// noteDraft hands on an existing draft of the latest tag, also from a later
// commit, so that the next run finishes a release whose own run failed.
func (p *publisher) noteDraft(j job) {
	if j.draft {
		p.draftTag = j.tag
	}
}

// reportDraft names the draft that is waiting for its assets, also as the
// draft-tag step output that later jobs build from.
func (p *publisher) reportDraft() error {
	if p.draftTag == "" {
		return nil
	}
	p.say("release %s is a draft; attach its assets, then run: wow-build-tools release finalize --tag %s", p.draftTag, p.draftTag)
	if p.opts.Output == "" {
		return nil
	}
	f, err := os.OpenFile(p.opts.Output, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("writing the draft-tag output: %w", err)
	}
	_, err = fmt.Fprintf(f, "draft-tag=%s\n", p.draftTag)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("writing the draft-tag output: %w", err)
	}
	return nil
}
