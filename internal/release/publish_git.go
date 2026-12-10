package release

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The identity of release commits, unless the GIT_AUTHOR_* and GIT_COMMITTER_*
// variables name another.
const (
	commitName  = "github-actions[bot]"
	commitEmail = "41898282+github-actions[bot]@users.noreply.github.com"
)

// gitRepo runs git at the top of a work tree, authenticated for origin.
type gitRepo struct {
	dir string
	env []string
}

func newGitRepo(dir, token string) (gitRepo, error) {
	g := gitRepo{dir: dir, env: append(os.Environ(), "GIT_TERMINAL_PROMPT=0")}
	for key, value := range map[string]string{
		"GIT_AUTHOR_NAME": commitName, "GIT_AUTHOR_EMAIL": commitEmail,
		"GIT_COMMITTER_NAME": commitName, "GIT_COMMITTER_EMAIL": commitEmail,
	} {
		if os.Getenv(key) == "" {
			g.env = append(g.env, key+"="+value)
		}
	}
	url, err := g.line("remote", "get-url", "--push", "origin")
	if err != nil {
		return gitRepo{}, fmt.Errorf("finding the origin remote: %w", err)
	}
	g.env = append(g.env, authEnv(url, token, os.Getenv("GIT_CONFIG_COUNT"))...)
	return g, nil
}

// authEnv configures git to send token to the host of an https remote, in place
// of any credential a checkout left configured. It goes through the environment
// to keep the token out of process arguments.
func authEnv(remote, token, configCount string) []string {
	repo, err := ParseRepo(remote)
	if token == "" || err != nil || !strings.HasPrefix(remote, "https://") {
		return nil
	}
	n, _ := strconv.Atoi(configCount)
	key := "http." + repo.Host + "/.extraheader"
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	var env []string
	// The empty value drops the headers configured so far.
	for i, value := range []string{"", "AUTHORIZATION: basic " + basic} {
		env = append(env,
			fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", n+i, key),
			fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n+i, value))
	}
	return append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", n+2))
}

func (g gitRepo) run(stdin string, env []string, args ...string) (string, error) {
	c := exec.Command("git", append([]string{"-C", g.dir}, args...)...)
	c.Env = append(slices.Clone(g.env), env...)
	c.Stdin = strings.NewReader(stdin)
	var stderr strings.Builder
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func (g gitRepo) output(args ...string) (string, error) { return g.run("", nil, args...) }

func (g gitRepo) line(args ...string) (string, error) {
	out, err := g.output(args...)
	return strings.TrimSpace(out), err
}

// author describes the identity a release commit is made with.
func (g gitRepo) author() string {
	ident, err := g.line("var", "GIT_AUTHOR_IDENT")
	if i := strings.LastIndex(ident, ">"); err == nil && i >= 0 {
		return ident[:i+1]
	}
	return commitName
}

// remoteState is what origin holds.
type remoteState struct {
	defaultBranch string
	branches      map[string]string
	// tags maps each version tag to the commit it points at.
	tags map[string]string
}

func (g gitRepo) remoteState() (remoteState, error) {
	out, err := g.output("ls-remote", "--symref", "origin")
	if err != nil {
		return remoteState{}, fmt.Errorf("reading origin: %w", err)
	}
	return parseRemoteRefs(out), nil
}

func parseRemoteRefs(out string) remoteState {
	s := remoteState{branches: map[string]string{}, tags: map[string]string{}}
	for _, line := range strings.Split(out, "\n") {
		value, ref, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if target, symref := strings.CutPrefix(value, "ref: refs/heads/"); symref {
			if ref == "HEAD" {
				s.defaultBranch = target
			}
			continue
		}
		s.add(value, ref)
	}
	return s
}

func (s remoteState) add(hash, ref string) {
	if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
		s.branches[branch] = hash
		return
	}
	tag, ok := strings.CutPrefix(ref, "refs/tags/")
	if !ok {
		return
	}
	// An annotated tag is listed again, peeled to its commit, right after.
	tag = strings.TrimSuffix(tag, "^{}")
	if _, err := ParseVersion(tag); err == nil {
		s.tags[tag] = hash
	}
}

// versionTagAt returns the highest version tag on commit, or an empty tag.
func (s remoteState) versionTagAt(commit string) (string, Version) {
	var tag string
	var best Version
	for name, hash := range s.tags {
		v, err := ParseVersion(name)
		if err == nil && hash == commit && commit != "" && (tag == "" || best.Less(v)) {
			tag, best = name, v
		}
	}
	return tag, best
}

func (g gitRepo) localVersionTags() (map[string]string, error) {
	out, err := g.output("for-each-ref", "--format=%(refname:lstrip=2) %(objectname) %(*objectname)", "refs/tags")
	if err != nil {
		return nil, err
	}
	tags := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if _, err := ParseVersion(fields[0]); err == nil {
			// The last field is the peeled commit of an annotated tag.
			tags[fields[0]] = fields[len(fields)-1]
		}
	}
	return tags, nil
}

// tagBelow returns the highest version tag reachable from commit whose version
// is lower than v, or "".
func (g gitRepo) tagBelow(commit string, v Version) (string, error) {
	out, err := g.output("tag", "--merged", commit)
	if err != nil {
		return "", err
	}
	var tag string
	var best Version
	for _, line := range strings.Split(out, "\n") {
		got, err := ParseVersion(line)
		if err == nil && got.Less(v) && (tag == "" || best.Less(got)) {
			tag, best = strings.TrimSpace(line), got
		}
	}
	return tag, nil
}

// ensureCommit fetches branch when its tip is not in this clone.
func (g gitRepo) ensureCommit(branch, commit string) error {
	if _, err := g.output("cat-file", "-e", commit+"^{commit}"); err == nil {
		return nil
	}
	if _, err := g.output("fetch", "--no-tags", "--no-write-fetch-head", "--refmap=", "origin", "refs/heads/"+branch); err != nil {
		return fmt.Errorf("fetching %s: %w", branch, err)
	}
	return nil
}

func (g gitRepo) isAncestor(commit, of string) bool {
	_, err := g.output("merge-base", "--is-ancestor", commit, of)
	return err == nil
}

// firstChild returns the commit that follows from on the first-parent history
// of to, or "".
func (g gitRepo) firstChild(from, to string) (string, error) {
	out, err := g.line("rev-list", "--first-parent", "--reverse", "--parents", from+".."+to, "--")
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(out, "\n")
	fields := strings.Fields(first)
	if len(fields) != 2 || fields[1] != from {
		return "", nil
	}
	return fields[0], nil
}

func globSpecs(patterns []string) []string {
	specs := make([]string, len(patterns))
	for i, p := range patterns {
		specs[i] = ":(glob)" + p
	}
	return specs
}

// onlyChanges reports whether commit has one parent and changes some files, all
// of them matching patterns.
func (g gitRepo) onlyChanges(commit string, patterns []string) bool {
	parents, err := g.line("log", "-1", "--format=%P", commit, "--")
	if err != nil || len(strings.Fields(parents)) != 1 {
		return false
	}
	args := []string{"diff-tree", "-r", "--no-commit-id", "--name-only", "-z", commit, "--"}
	all, errAll := g.output(args...)
	matched, errMatched := g.output(append(args, globSpecs(patterns)...)...)
	return errAll == nil && errMatched == nil && all != "" && all == matched
}

// changedFiles lists the files matching patterns that differ from HEAD, ignored
// ones included, as @semantic-release/git does.
func (g gitRepo) changedFiles(patterns []string) ([]string, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	var files []string
	for _, args := range [][]string{
		{"diff", "--name-only", "--no-renames", "-z", "HEAD", "--"},
		{"ls-files", "--others", "-z", "--"},
	} {
		out, err := g.output(append(args, globSpecs(patterns)...)...)
		if err != nil {
			return nil, err
		}
		files = append(files, strings.FieldsFunc(out, func(r rune) bool { return r == 0 })...)
	}
	slices.Sort(files)
	files = slices.Compact(files)
	return files, g.checkPresent(files)
}

func (g gitRepo) checkPresent(files []string) error {
	for _, f := range files {
		if _, err := os.Lstat(filepath.Join(g.dir, f)); errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("release asset %s has been deleted", f)
		}
	}
	return nil
}

func literalSpecs(files []string) []string {
	specs := make([]string, len(files))
	for i, f := range files {
		specs[i] = ":(literal)" + f
	}
	return specs
}

// commitFiles makes a commit of files on top of parent without moving any
// branch or touching the index.
func (g gitRepo) commitFiles(parent string, files []string, message string) (commit string, err error) {
	tmp, err := os.MkdirTemp("", "wbt-release-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tmp)) }()
	index := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	if _, err := g.run("", index, "read-tree", parent); err != nil {
		return "", err
	}
	if _, err := g.run("", index, append([]string{"add", "--force", "--"}, literalSpecs(files)...)...); err != nil {
		return "", err
	}
	tree, err := g.run("", index, "write-tree")
	if err != nil {
		return "", err
	}
	out, err := g.run(message+"\n", nil, "commit-tree", strings.TrimSpace(tree), "-p", parent, "-F", "-")
	return strings.TrimSpace(out), err
}

// mirror brings this clone up to date with a pushed release.
func (g gitRepo) mirror(branch, parent, commit, tag string, files []string) error {
	if commit != parent {
		if _, err := g.output("update-ref", "refs/heads/"+branch, commit, parent); err != nil {
			return err
		}
		if _, err := g.output(append([]string{"reset", "--quiet", commit, "--"}, literalSpecs(files)...)...); err != nil {
			return err
		}
	}
	_, err := g.output("update-ref", "refs/tags/"+tag, commit)
	return err
}
