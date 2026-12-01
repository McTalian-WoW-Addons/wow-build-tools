package locale

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// releaseRules maps a conventional-commit type to the bump it triggers. It
// mirrors the commit-analyzer config in .releaserc.json (conventionalcommits
// preset defaults plus the repo's locale and toc releaseRules); a test keeps
// the custom types in step with that file.
var releaseRules = map[string]string{
	"feat":   "minor",
	"fix":    "patch",
	"perf":   "patch",
	"revert": "patch",
	"locale": "patch",
	"toc":    "patch",
}

var (
	commitHeaderRe  = regexp.MustCompile(`^(\w+)(?:\([^)]*\))?(!)?:\s`)
	breakingFooter  = regexp.MustCompile(`(?m)^BREAKING[ -]CHANGE:`)
	bumpPrecedences = map[string]int{"patch": 1, "minor": 2, "major": 3}
)

// BumpFromMessages returns the highest bump (major, minor or patch) implied by
// the given full commit messages, or "" when none triggers a release.
func BumpFromMessages(messages []string) string {
	best := ""
	for _, msg := range messages {
		level := ""
		if breakingFooter.MatchString(msg) {
			level = "major"
		}
		if m := commitHeaderRe.FindStringSubmatch(strings.TrimSpace(msg)); m != nil {
			if m[2] == "!" {
				level = "major"
			} else if level == "" {
				level = releaseRules[m[1]]
			}
		}
		if bumpPrecedences[level] > bumpPrecedences[best] {
			best = level
		}
	}
	return best
}

// CommitMessages returns the full messages of the non-merge commits between
// the merge base of baseRef and HEAD, and HEAD, in the repo containing dir.
func CommitMessages(dir, baseRef string) ([]string, error) {
	mb, err := exec.Command("git", "-C", dir, "merge-base", baseRef, "HEAD").Output()
	if err != nil {
		return nil, fmt.Errorf("finding merge base of %s and HEAD in %s: %w", baseRef, dir, err)
	}
	out, err := exec.Command("git", "-C", dir, "log", "--no-merges", "--format=%B%x00",
		strings.TrimSpace(string(mb))+"..HEAD").Output()
	if err != nil {
		return nil, fmt.Errorf("reading commits since %s: %w", baseRef, err)
	}
	var msgs []string
	for _, m := range strings.Split(string(out), "\x00") {
		if m = strings.TrimSpace(m); m != "" {
			msgs = append(msgs, m)
		}
	}
	return msgs, nil
}

// ErrNoRelease means no commit in the range triggers a release.
var ErrNoRelease = errors.New("no release-triggering commits")

// AutoBump computes the bump from the commits since baseRef. It errors when
// no commit triggers a release, since there is then no pending version.
func AutoBump(dir, baseRef string) (string, error) {
	msgs, err := CommitMessages(dir, baseRef)
	if err != nil {
		return "", err
	}
	bump := BumpFromMessages(msgs)
	if bump == "" {
		return "", fmt.Errorf("%w between %s and HEAD (%d commits); pass --bump explicitly", ErrNoRelease, baseRef, len(msgs))
	}
	return bump, nil
}
