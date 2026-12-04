package release

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const versionPlaceholder = "${nextRelease.version}"

var placeholderRe = regexp.MustCompile(`\$\{[^}]*\}`)

// messageValues are the git.message placeholders that can be filled in.
func messageValues(j job, branch, previousTag, bump string) map[string]string {
	return map[string]string{
		versionPlaceholder:       j.version,
		"${nextRelease.gitTag}":  j.tag,
		"${nextRelease.notes}":   j.notes,
		"${nextRelease.type}":    bump,
		"${lastRelease.version}": strings.TrimPrefix(previousTag, "v"),
		"${lastRelease.gitTag}":  previousTag,
		"${branch}":              branch,
	}
}

// checkGitConfig rejects a release commit that could not be made as written.
func checkGitConfig(g GitConfig) error {
	for _, a := range g.Assets {
		if strings.HasPrefix(a, "!") {
			return fmt.Errorf("git.assets: negated pattern %q is not supported", a)
		}
	}
	if strings.Contains(g.Message, "<%") {
		return errors.New("git.message: only ${...} placeholders are supported")
	}
	known := messageValues(job{}, "", "", "")
	for _, ph := range placeholderRe.FindAllString(g.Message, -1) {
		if _, ok := known[ph]; !ok {
			return fmt.Errorf("git.message: unsupported placeholder %s", ph)
		}
	}
	header, _, _ := strings.Cut(g.Message, "\n")
	if !strings.Contains(header, versionPlaceholder) {
		return fmt.Errorf("git.message: the first line needs %s, so that an interrupted release can be recognized", versionPlaceholder)
	}
	return nil
}

func renderMessage(template string, values map[string]string) string {
	return placeholderRe.ReplaceAllStringFunc(template, func(ph string) string { return values[ph] })
}

// releaseSubjectRe matches the headers that template renders, capturing the
// version.
func releaseSubjectRe(template string) *regexp.Regexp {
	header, _, _ := strings.Cut(template, "\n")
	var b strings.Builder
	b.WriteString("^")
	captured := false
	last := 0
	for _, loc := range placeholderRe.FindAllStringIndex(header, -1) {
		b.WriteString(regexp.QuoteMeta(header[last:loc[0]]))
		if header[loc[0]:loc[1]] == versionPlaceholder && !captured {
			b.WriteString(`(\d+\.\d+\.\d+)`)
			captured = true
		} else {
			b.WriteString(".*?")
		}
		last = loc[1]
	}
	b.WriteString(regexp.QuoteMeta(strings.TrimRight(header[last:], " \t")) + "$")
	return regexp.MustCompile(b.String())
}

// addCommit plans the release commit of a new release, when the config asks for
// one and its assets have changed.
func (p *publisher) addCommit(j *job, plan RangePlan) error {
	if p.cfg.Git == nil {
		return nil
	}
	files, err := p.git.changedFiles(p.cfg.Git.Assets)
	if err != nil || len(files) == 0 {
		return err
	}
	j.files = files
	j.message = renderMessage(p.cfg.Git.Message, messageValues(*j, p.branch, plan.PreviousTag, plan.Bump))
	return nil
}
