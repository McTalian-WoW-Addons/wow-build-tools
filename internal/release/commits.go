package release

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

var (
	commitHeaderRe  = regexp.MustCompile(`^(\w+)(?:\(([^)]*)\))?(!)?:\s`)
	breakingFooter  = regexp.MustCompile(`(?m)^BREAKING[ -]CHANGE:`)
	bumpPrecedences = map[string]int{"patch": 1, "minor": 2, "major": 3}
)

// parseMessage turns a full commit message into an Entry. It reports false for
// a message that has neither a conventional header nor a breaking footer.
func parseMessage(msg string) (Entry, bool) {
	e := Entry{Message: msg, Breaking: breakingFooter.MatchString(msg)}
	trimmed := strings.TrimSpace(msg)
	m := commitHeaderRe.FindStringSubmatch(trimmed)
	if m == nil {
		e.Description, _, _ = strings.Cut(trimmed, "\n")
		return e, e.Breaking
	}
	e.Type, e.Scope = m[1], m[2]
	e.Breaking = e.Breaking || m[3] == "!"
	// The match ends with the whitespace after the colon; keep it so that an
	// empty header description does not pick up the next line.
	rest, _, _ := strings.Cut(trimmed[len(m[0])-1:], "\n")
	e.Description = strings.TrimSpace(rest)
	return e, true
}

// level returns the bump an entry triggers under rules, or "".
func (e Entry) level(rules map[string]string) string {
	if e.Breaking {
		return "major"
	}
	return rules[e.Type]
}

func highestBump(rules map[string]string, entries []Entry) string {
	best := ""
	for _, e := range entries {
		if level := e.level(rules); bumpPrecedences[level] > bumpPrecedences[best] {
			best = level
		}
	}
	return best
}

// BumpFromMessages returns the highest bump (major, minor or patch) implied by
// the given full commit messages under cfg.Rules, or "" when none triggers a
// release.
func BumpFromMessages(cfg Config, messages []string) string {
	var entries []Entry
	for _, msg := range messages {
		if e, ok := parseMessage(msg); ok {
			entries = append(entries, e)
		}
	}
	return highestBump(cfg.Rules, entries)
}

type commit struct{ hash, message string }

// commitsSince returns the non-merge commits between the merge base of baseRef
// and HEAD, and HEAD, in the repo containing dir.
func commitsSince(dir, baseRef string) ([]commit, error) {
	mb, err := exec.Command("git", "-C", dir, "merge-base", baseRef, "HEAD").Output()
	if err != nil {
		return nil, fmt.Errorf("finding merge base of %s and HEAD in %s: %w", baseRef, dir, err)
	}
	out, err := exec.Command("git", "-C", dir, "log", "--no-merges", "--format=%H%x00%B%x00",
		strings.TrimSpace(string(mb))+"..HEAD").Output()
	if err != nil {
		return nil, fmt.Errorf("reading commits since %s: %w", baseRef, err)
	}
	// The output is NUL-terminated hash and message pairs.
	fields := strings.Split(string(out), "\x00")
	var commits []commit
	for i := 0; i+1 < len(fields); i += 2 {
		if m := strings.TrimSpace(fields[i+1]); m != "" {
			commits = append(commits, commit{hash: strings.TrimSpace(fields[i]), message: m})
		}
	}
	return commits, nil
}

// CommitMessages returns the full messages of the non-merge commits between
// the merge base of baseRef and HEAD, and HEAD, in the repo containing dir.
func CommitMessages(dir, baseRef string) ([]string, error) {
	commits, err := commitsSince(dir, baseRef)
	if err != nil {
		return nil, err
	}
	var msgs []string
	for _, c := range commits {
		msgs = append(msgs, c.message)
	}
	return msgs, nil
}

// CommitStrategy plans a release from conventional-commit messages.
type CommitStrategy struct{ Config Config }

var _ Strategy = CommitStrategy{}

// Plan implements Strategy.
func (s CommitStrategy) Plan(dir, baseRef string) (Plan, error) {
	commits, err := commitsSince(dir, baseRef)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{commits: len(commits)}
	for _, c := range commits {
		if e, ok := parseMessage(c.message); ok {
			e.Hash = c.hash
			p.Entries = append(p.Entries, e)
		}
	}
	p.Bump = highestBump(s.Config.Rules, p.Entries)
	return p, nil
}

// ErrNoRelease means no commit in the range triggers a release.
var ErrNoRelease = errors.New("no release-triggering commits")

// AutoBump computes the bump from the commits since baseRef. It errors when
// no commit triggers a release, since there is then no pending version.
func AutoBump(cfg Config, dir, baseRef string) (string, error) {
	p, err := CommitStrategy{Config: cfg}.Plan(dir, baseRef)
	if err != nil {
		return "", err
	}
	if p.Bump == "" {
		return "", fmt.Errorf("%w between %s and HEAD (%d commits); pass --bump explicitly", ErrNoRelease, baseRef, p.commits)
	}
	return p.Bump, nil
}
