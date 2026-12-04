package release

import (
	"fmt"
	"os/exec"
	"strings"
)

// firstVersion is the version of a repository's first release, whatever the
// bump, as in semantic-release.
var firstVersion = Version{1, 0, 0}

// Trigger is a change that on its own would cause a release.
type Trigger struct {
	Bump  string
	Entry Entry
}

// RangePlan is the release that the commits in From..To amount to.
type RangePlan struct {
	Plan
	// From is the ref the range starts after, or "" for the whole history.
	From string
	To   string
	// PreviousTag is the version tag the release follows, or "" for a first
	// release.
	PreviousTag string
	// Next is the version to release, or "" when nothing triggers a release.
	Next string
	// Triggers lists the changes that cause the release, newest first.
	Triggers []Trigger
}

// CommitCount is the number of non-merge commits in the range.
func (p RangePlan) CommitCount() int { return p.commits }

func gitOutput(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("git %s in %s: %w: %s", args[0], dir, err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return "", fmt.Errorf("git %s in %s: %w", args[0], dir, err)
	}
	return string(out), nil
}

func verifyCommit(dir, ref string) error {
	if _, err := gitOutput(dir, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}"); err != nil {
		return fmt.Errorf("%q is not a commit: %w", ref, err)
	}
	return nil
}

// latestMergedTag returns the highest MAJOR.MINOR.PATCH tag reachable from ref,
// with its version, or an empty tag when there is none.
func latestMergedTag(dir, ref string) (string, Version, error) {
	out, err := gitOutput(dir, "tag", "--merged", ref)
	if err != nil {
		return "", Version{}, err
	}
	var tag string
	var best Version
	for _, line := range strings.Split(out, "\n") {
		v, err := ParseVersion(line)
		if err == nil && (tag == "" || best.less(v)) {
			tag, best = strings.TrimSpace(line), v
		}
	}
	return tag, best, nil
}

// previousRelease finds the release that a range starting at from follows. A
// from that is itself a version tag is that release; any other ref follows the
// highest version tag it contains.
func previousRelease(dir, from, to string) (string, Version, error) {
	if from == "" {
		return latestMergedTag(dir, to)
	}
	if err := verifyCommit(dir, from); err != nil {
		return "", Version{}, err
	}
	if v, err := ParseVersion(from); err == nil {
		return from, v, nil
	}
	return latestMergedTag(dir, from)
}

// rangeCommits returns the non-merge commits in from..to, newest first. An
// empty from means everything reachable from to.
func rangeCommits(dir, from, to string) ([]commit, error) {
	return logCommits(dir, from, to, "--no-merges")
}

// logCommits is rangeCommits with merges, unless filters leave them out.
func logCommits(dir, from, to string, filters ...string) ([]commit, error) {
	revs := to
	if from != "" {
		revs = from + ".." + to
	}
	args := append([]string{"log", "--format=%H%x00%B%x00"}, filters...)
	out, err := gitOutput(dir, append(args, "--end-of-options", revs, "--")...)
	if err != nil {
		return nil, err
	}
	// The output is NUL-terminated hash and message pairs.
	fields := strings.Split(out, "\x00")
	var commits []commit
	for i := 0; i+1 < len(fields); i += 2 {
		if m := strings.TrimSpace(fields[i+1]); m != "" {
			commits = append(commits, commit{hash: strings.TrimSpace(fields[i]), message: m})
		}
	}
	return commits, nil
}

// dropReverted removes each revert commit together with the commit it reverts,
// when both are in the range, as semantic-release does.
func dropReverted(commits []commit) []commit {
	dropped := map[int]bool{}
	// Oldest first, so that reverting a revert pairs up the later two.
	for i := len(commits) - 1; i >= 0; i-- {
		m := revertRe.FindStringSubmatch(commits[i].message)
		if m == nil || m[2] == "" {
			continue
		}
		if j := findReverted(commits, i, m[1], m[2], dropped); j >= 0 {
			dropped[i], dropped[j] = true, true
		}
	}
	var kept []commit
	for i, c := range commits {
		if !dropped[i] {
			kept = append(kept, c)
		}
	}
	return kept
}

// findReverted returns the index of the commit older than index i that has the
// given header and hash prefix, or -1.
func findReverted(commits []commit, i int, header, hash string, dropped map[int]bool) int {
	for j := i + 1; j < len(commits); j++ {
		first, _, _ := strings.Cut(commits[j].message, "\n")
		if !dropped[j] && strings.HasPrefix(commits[j].hash, hash) && strings.TrimSpace(first) == strings.TrimSpace(header) {
			return j
		}
	}
	return -1
}

func planCommits(cfg Config, commits []commit) (Plan, []Trigger) {
	p := Plan{commits: len(commits)}
	var triggers []Trigger
	for _, c := range dropReverted(commits) {
		e, ok := parseMessage(c.message)
		if !ok {
			continue
		}
		e.Hash = c.hash
		p.Entries = append(p.Entries, e)
		if level := e.level(cfg.Rules); level != "" {
			triggers = append(triggers, Trigger{Bump: level, Entry: e})
		}
	}
	p.Bump = highestBump(cfg.Rules, p.Entries)
	return p, triggers
}

// checkHistory rejects a shallow clone with no version tag in sight, which
// would otherwise pass for a repository that has never released.
func checkHistory(dir, previousTag string) error {
	if previousTag != "" {
		return nil
	}
	out, err := gitOutput(dir, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) == "true" {
		return fmt.Errorf("%s is a shallow clone with no version tag in reach; fetch the full history", dir)
	}
	return nil
}

// PlanRange plans the release made of the commits in from..to in the repository
// containing dir. An empty to means HEAD; an empty from means the highest
// version tag reachable from to. Tags that are not plain MAJOR.MINOR.PATCH,
// such as moving major tags, are ignored.
func PlanRange(cfg Config, dir, from, to string) (RangePlan, error) {
	if to == "" {
		to = "HEAD"
	}
	if err := verifyCommit(dir, to); err != nil {
		return RangePlan{}, err
	}
	tag, previous, err := previousRelease(dir, from, to)
	if err != nil {
		return RangePlan{}, err
	}
	if err := checkHistory(dir, tag); err != nil {
		return RangePlan{}, err
	}
	if from == "" {
		from = tag
	}
	commits, err := rangeCommits(dir, from, to)
	if err != nil {
		return RangePlan{}, err
	}
	plan, triggers := planCommits(cfg, commits)
	p := RangePlan{Plan: plan, From: from, To: to, PreviousTag: tag, Triggers: triggers}
	if p.Bump == "" {
		return p, nil
	}
	next := firstVersion
	if tag != "" {
		if next, err = previous.Bump(p.Bump); err != nil {
			return RangePlan{}, err
		}
	}
	p.Next = next.String()
	return p, nil
}
