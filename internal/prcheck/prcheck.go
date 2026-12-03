// Package prcheck decides how a pull request may be merged and what each way
// of merging it would release.
package prcheck

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/commitlint"
	"github.com/McTalian/wow-build-tools/internal/release"
)

// noRelease is the release type of changes that release nothing.
const noRelease = "no-release"

var titleTypePattern = regexp.MustCompile(`^[a-z]+`)

// Options describes the pull request to validate.
type Options struct {
	// Base and Head bound the commits of the pull request. They are not used
	// with CommitsFile.
	Base, Head string
	// Title is the commit header a squash merge would create.
	Title         string
	SquashAllowed bool
	RebaseAllowed bool
	// RepoRoot is the repository to read commits from; "" means the current
	// directory.
	RepoRoot string
	// CommitsFile, when set, is a JSON array of commit messages to use instead
	// of the git history.
	CommitsFile string
}

// Result is the outcome of Validate. Its JSON form is what the release
// workflows read: fields that do not apply are left out.
type Result struct {
	SquashValid       bool     `json:"squashValid"`
	TitleType         string   `json:"titleType,omitempty"`
	TitleReleaseType  string   `json:"titleReleaseType,omitempty"`
	RebaseValid       bool     `json:"rebaseValid"`
	CommitReleaseType string   `json:"commitReleaseType,omitempty"`
	Valid             bool     `json:"valid"`
	Consistent        *bool    `json:"consistent,omitempty"`
	Error             string   `json:"error,omitempty"`
	Labels            []string `json:"labels,omitempty"`
}

// Validate lints the title and commits of a pull request, for whichever ways of
// merging are allowed, and picks its labels. It errors only when the commits
// cannot be read.
func Validate(opts Options) (Result, error) {
	var r Result
	if opts.SquashAllowed {
		r.checkTitle(opts.Title)
	}
	if opts.RebaseAllowed {
		messages, err := commitMessages(opts)
		if err != nil {
			return Result{}, err
		}
		r.checkCommits(messages)
	}
	r.Valid = r.SquashValid || r.RebaseValid
	r.checkConsistency()
	r.Labels = r.labels()
	return r, nil
}

// checkTitle validates the title. An empty one is rejected here, because the
// linter exempts empty messages.
func (r *Result) checkTitle(title string) {
	r.SquashValid = strings.TrimSpace(title) != "" && lints(title)
	r.TitleType = titleTypePattern.FindString(title)
	if r.TitleType == "" {
		r.TitleType = "unknown"
	}
	r.TitleReleaseType = releaseType(title)
}

func (r *Result) checkCommits(messages []string) {
	r.RebaseValid = !slices.ContainsFunc(messages, func(m string) bool { return !lints(m) })
	r.CommitReleaseType = releaseType(messages...)
}

// checkConsistency compares the two ways of merging when both are open.
func (r *Result) checkConsistency() {
	if !r.SquashValid || !r.RebaseValid {
		return
	}
	consistent := r.TitleReleaseType == r.CommitReleaseType
	r.Consistent = &consistent
	if !consistent {
		r.Error = fmt.Sprintf("PR title implies %s but commits imply %s", r.TitleReleaseType, r.CommitReleaseType)
	}
}

// labels returns the labels the pull request should carry: none when it cannot
// be merged, or when the ways of merging it would release different things.
func (r *Result) labels() []string {
	switch {
	case r.SquashValid && r.RebaseValid:
		if r.TitleReleaseType != r.CommitReleaseType {
			return nil
		}
		return []string{"squash-valid", "rebase-valid", "release:" + r.TitleReleaseType}
	case r.SquashValid:
		return []string{"squash-valid", "release:" + r.TitleReleaseType}
	case r.RebaseValid:
		return []string{"rebase-valid", "release:" + r.CommitReleaseType}
	}
	return nil
}

func lints(message string) bool {
	return commitlint.Lint(message, commitlint.DefaultRules()).Valid()
}

func releaseType(messages ...string) string {
	if bump := release.BumpFromMessages(release.DefaultConfig(), messages); bump != "" {
		return bump
	}
	return noRelease
}

// commitMessages returns the messages of the pull request's commits.
func commitMessages(opts Options) ([]string, error) {
	if opts.CommitsFile != "" {
		return messagesFromFile(opts.CommitsFile)
	}
	return messagesFromGit(opts.RepoRoot, opts.Base, opts.Head)
}

// messagesFromFile reads messages supplied as data, for callers that must not
// check out the pull request.
func messagesFromFile(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading commits file: %w", err)
	}
	var messages []string
	if err := json.Unmarshal(data, &messages); err != nil {
		return nil, fmt.Errorf("parsing commits file %s as a JSON array of strings: %w", path, err)
	}
	return messages, nil
}

// messagesFromGit returns the full messages of the commits in base..head.
func messagesFromGit(dir, base, head string) ([]string, error) {
	if dir == "" {
		dir = "."
	}
	cmd := exec.Command("git", "-C", dir, "log", "-z", "--format=%B", "--end-of-options", base+".."+head, "--")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("reading commits %s..%s in %s: %w: %s", base, head, dir, err, strings.TrimSpace(stderr.String()))
	}
	if len(out) == 0 {
		return nil, nil
	}
	messages := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	for i := range messages {
		messages[i] = strings.TrimRight(messages[i], "\n")
	}
	return messages, nil
}
