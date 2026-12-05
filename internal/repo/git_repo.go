package repo

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/McTalian/wow-build-tools/internal/tokens"
)

type GitRepo struct {
	BaseVcsRepo
	repo                *Repo
	gitRepo             *git.Repository
	worktree            *git.Worktree
	headRef             *plumbing.Reference
	commit              *object.Commit
	ignorePatterns      []gitignore.Pattern
	originURL           string
	isGitHubUrl         bool
	gitHubUrl           string
	gitHubSlug          string
	projectTimestamp    int64
	projectHash         string
	previousVersionHash string
}

func (gR *GitRepo) IsGitHubHosted() bool {
	return gR.isGitHubUrl
}

func (gR *GitRepo) GetGitHubSlug() string {
	return gR.gitHubSlug
}

func (gR *GitRepo) GetGitHubOwnerAndRepo() (string, string) {
	segments := strings.Split(gR.gitHubSlug, "/")
	if len(segments) == 2 {
		return segments[0], segments[1]
	}
	return "", ""
}

func (gR *GitRepo) GetCurrentTag() string {
	return gR.CurrentTag
}

func (gR *GitRepo) GetPreviousVersion() string {
	return gR.PreviousVersion
}

func (gR *GitRepo) GetProjectVersion() string {
	return gR.ProjectVersion
}

func (gR *GitRepo) GetRepoRoot() string {
	return gR.repo.GetRepoRoot()
}

var urlPathSeparator = "/"

func (gR *GitRepo) parseGitHubURL() {
	gitHubUrl := strings.TrimSuffix(strings.TrimSuffix(gR.originURL, ".git"), urlPathSeparator)
	segments := strings.Split(gitHubUrl, "github.com")
	if len(segments) == 2 {
		httpify := strings.NewReplacer("git@", "https://", "github.com:", "github.com/")
		gitHubUrl = httpify.Replace(gitHubUrl)
		gR.gitHubUrl = gitHubUrl
		slug := strings.TrimPrefix(strings.TrimPrefix(segments[1], urlPathSeparator), ":")
		slugSegments := strings.Split(slug, urlPathSeparator)
		if len(slugSegments) == 2 {
			gR.gitHubSlug = slug
		} else {
			logger.Warn("Invalid GitHub slug: %s", slug)
		}
	} else {
		logger.Warn("Invalid GitHub URL: %s", gitHubUrl)
	}
}

func (gR *GitRepo) openRepo() error {
	var err error
	// EnableDotGitCommonDir lets go-git read the shared config (remotes, etc.)
	// when the repo root is a linked worktree whose .git is a file.
	gR.gitRepo, err = git.PlainOpenWithOptions(gR.repo.GetRepoRoot(), &git.PlainOpenOptions{
		EnableDotGitCommonDir: true,
	})
	if err != nil {
		return fmt.Errorf("failed to open git repository: %w", err)
	}

	originRemote, err := gR.gitRepo.Remote("origin")
	if err != nil {
		return fmt.Errorf("failed to get origin remote: %w", err)
	}

	gR.originURL = originRemote.Config().URLs[0]
	gR.isGitHubUrl = strings.Contains(gR.originURL, "github.com")
	if gR.isGitHubUrl {
		gR.parseGitHubURL()
	}

	gR.worktree, err = gR.gitRepo.Worktree()
	if err != nil {
		return fmt.Errorf("failed to get worktree: %w", err)
	}

	return nil
}

func (gR *GitRepo) getUntrackedFiles() ([]gitignore.Pattern, error) {
	// Get the untracked files.
	status, err := gR.worktree.Status()
	if err != nil {
		return nil, fmt.Errorf("failed to get worktree status: %v", err)
	}

	var untrackedFiles []gitignore.Pattern
	for file, stat := range status {
		if stat.Worktree == git.Untracked {
			untrackedFiles = append(untrackedFiles, gitignore.ParsePattern(file, []string{}))
		}
	}

	return untrackedFiles, nil
}

func (gR *GitRepo) getIgnores() ([]gitignore.Pattern, error) {
	patterns, err := gitignore.ReadPatterns(gR.worktree.Filesystem, []string{})
	if err != nil {
		return nil, fmt.Errorf("failed to read patterns: %w", err)
	}

	logger.Verbose("Found %d gitignore patterns", len(patterns))

	untrackedFiles, err := gR.getUntrackedFiles()
	if err != nil {
		return nil, fmt.Errorf("failed to get untracked files: %w", err)
	}

	logger.Verbose("Found %d untracked files", len(untrackedFiles))

	patterns = append(patterns, untrackedFiles...)

	return patterns, nil
}

func (gR *GitRepo) IsIgnored(path string, isDir bool) bool {
	for _, pattern := range gR.ignorePatterns {
		result := pattern.Match(strings.Split(path, string(os.PathSeparator)), isDir)
		if result == gitignore.Exclude {
			return true
		}
	}

	return false
}

func (gR *GitRepo) populateCommitInfo() error {
	var err error
	gR.headRef, err = gR.gitRepo.Head()
	if err != nil {
		return fmt.Errorf("failed to get HEAD reference: %w", err)
	}

	gR.commit, err = gR.gitRepo.CommitObject(gR.headRef.Hash())
	if err != nil {
		return fmt.Errorf("failed to get commit object: %w", err)
	}

	return nil
}

func (gR *GitRepo) getProjectHash() (string, error) {
	// The Hash method returns the commit hash; convert it to a string.
	projectHash := gR.headRef.Hash().String()
	if projectHash == "" {
		return "", fmt.Errorf("failed to get project hash")
	}
	return projectHash, nil
}

func (gR *GitRepo) getProjectAuthor() (string, error) {
	if gR.IsGitHubHosted() {
		author, repo := gR.GetGitHubOwnerAndRepo()
		if author != "" && repo != "" {
			return author, nil
		}
	}
	return gR.commit.Author.Name, nil
}

func (gR *GitRepo) getProjectTimestamp() (int64, error) {
	return gR.commit.Author.When.Unix(), nil
}

func (gR *GitRepo) getProjectRevision() (int, error) {
	commitIter, err := gR.gitRepo.Log(&git.LogOptions{
		From: gR.headRef.Hash(),
	})
	if err != nil {
		return 0, fmt.Errorf("failed to get commit log: %w", err)
	}
	defer commitIter.Close()

	// Iterate through the commits and count them.
	count := 0
	err = commitIter.ForEach(func(c *object.Commit) error {
		count++
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("error iterating commits: %w", err)
	}

	return count, nil
}

// isMovingAlias reports whether short is a less specific name for long, as the
// moving tag "v2" is for "v2.1.0" when both point at the same commit.
func isMovingAlias(short, long tagNameHash) bool {
	return short.Hash == long.Hash &&
		strings.HasPrefix(strings.TrimPrefix(long.Name, "v"), strings.TrimPrefix(short.Name, "v")+".")
}

// withoutMovingAliases drops every tag that has a more specific tag on the same
// commit. The tag named keep is never dropped.
func withoutMovingAliases(tags []tagNameHash, keep string) []tagNameHash {
	kept := make([]tagNameHash, 0, len(tags))
	for _, tag := range tags {
		hasLonger := slices.ContainsFunc(tags, func(other tagNameHash) bool {
			return isMovingAlias(tag, other)
		})
		if tag.Name == keep || !hasLonger {
			kept = append(kept, tag)
		}
	}
	return kept
}

// pickHeadTag chooses the project tag among the tags on HEAD: moving aliases and
// tags that are not versions give way, then the lowest version wins.
func pickHeadTag(tags []tagNameHash) string {
	candidates := withoutMovingAliases(tags, "")
	versions := filterTags(candidates, func(t tagNameHash) bool { return isVersionTag(t.Name) })
	if len(versions) > 0 {
		candidates = versions
	}
	return slices.MinFunc(candidates, func(i, j tagNameHash) int {
		return compareTagNames(i.Name, j.Name)
	}).Name
}

// sortTagNameHashes orders tags from newest to oldest.
func sortTagNameHashes(tagNameHashes []tagNameHash) {
	slices.SortFunc(tagNameHashes, func(e1, e2 tagNameHash) int {
		return compareTagNames(e2.Name, e1.Name)
	})
}

func filterTags(tags []tagNameHash, keep func(tagNameHash) bool) []tagNameHash {
	return slices.DeleteFunc(slices.Clone(tags), func(t tagNameHash) bool { return !keep(t) })
}

func isAlphaTag(name string) bool {
	return strings.Contains(name, "alpha")
}

func isPreReleaseTag(name string) bool {
	return isAlphaTag(name) || strings.Contains(name, "beta")
}

// previousTag finds the tag that the changelog of current, a tag on head, starts
// from. A release follows the last release. As in the BigWigs packager, an alpha
// or beta follows the last beta or release on an earlier commit.
func previousTag(all []tagNameHash, current string, head plumbing.Hash) (tagNameHash, bool) {
	preRelease := isPreReleaseTag(current)
	candidates := filterTags(all, func(t tagNameHash) bool {
		if t.Name == current {
			return true
		}
		if preRelease {
			return !isAlphaTag(t.Name) && t.Hash != head
		}
		return !isPreReleaseTag(t.Name)
	})
	candidates = withoutMovingAliases(candidates, current)
	sortTagNameHashes(candidates)

	// A tag that is not a version has no place among the versions, so it follows
	// the newest one.
	if !isVersionTag(current) {
		newest := slices.IndexFunc(candidates, func(t tagNameHash) bool {
			return t.Hash != head && isVersionTag(t.Name)
		})
		if newest != -1 {
			return candidates[newest], true
		}
	}

	index := slices.IndexFunc(candidates, func(t tagNameHash) bool { return t.Name == current })
	if index == -1 || index == len(candidates)-1 {
		return tagNameHash{}, false
	}
	return candidates[index+1], true
}

type tagNameHash struct {
	Name string
	Hash plumbing.Hash
}

func newTagNameHash(name string, hash plumbing.Hash) tagNameHash {
	return tagNameHash{Name: name, Hash: hash}
}

// tagCommitHash follows annotated tags, including tags of tags, to the object
// they point at. A lightweight tag's hash is returned unchanged.
func (gR *GitRepo) tagCommitHash(hash plumbing.Hash) plumbing.Hash {
	for {
		tag, err := gR.gitRepo.TagObject(hash)
		if err != nil {
			return hash
		}
		hash = tag.Target
	}
}

// GetProjectTag retrieves a tag associated with HEAD and provides both an "always" (fallback) and the most recent tag.
// It returns two values: siTag (for the exact tag) and siTagAbbrev (for the abbreviated form).
func (gR *GitRepo) getProjectTag() (tag7 string, tag0 string, tagCount int, err error) {
	var githubRefName, githubTag7, githubTag0 string
	if githubRef := os.Getenv("GITHUB_REF"); strings.HasPrefix(githubRef, "refs/tags/") {
		githubRefName = os.Getenv("GITHUB_REF_NAME")
	}

	refIter, err := gR.gitRepo.Tags()
	if err != nil {
		return "", "", 0, fmt.Errorf("failed to get tag objects: %w", err)
	}
	defer refIter.Close()

	matchingTags := make([]tagNameHash, 0)
	tagCount = 0
	allTags := make([]tagNameHash, 0)
	err = refIter.ForEach(func(t *plumbing.Reference) error {
		tagCount++
		commitHash := gR.tagCommitHash(t.Hash())
		if commitHash == gR.headRef.Hash() {
			matchingTags = append(matchingTags, newTagNameHash(t.Name().Short(), commitHash))
		}

		if t.Type() != plumbing.HashReference {
			// logger.Verbose("Skipping non-hash reference %s", ref.Name())
			return nil
		}

		tagName := t.Name().Short()
		if tagName == "" {
			// logger.Verbose("Skipping empty tag name")
			return nil
		}

		if t.Name().Short() == plumbing.ReferenceName(githubRefName).String() {
			githubTag7 = tagName
			githubTag0 = tagName
		}

		allTags = append(allTags, newTagNameHash(tagName, commitHash))
		return nil
	})
	if err != nil {
		return "", "", tagCount, fmt.Errorf("failed to iterate tags: %w", err)
	}

	if tagCount == 0 {
		// No tags found.
		tag0 = gR.headRef.Hash().String()[:7]
		tag7 = tag0
		return
	}

	if githubTag7 != "" || len(matchingTags) > 0 {
		if githubTag7 != "" {
			tag7 = githubTag7
			tag0 = githubTag0
		} else {
			tag7 = pickHeadTag(matchingTags)
			tag0 = tag7
		}

		if previous, ok := previousTag(allTags, tag7, gR.headRef.Hash()); ok {
			gR.PreviousVersion = previous.Name
			gR.previousVersionHash = previous.Hash.String()
		}

		return tag7, tag0, tagCount, nil
	}

	releases := filterTags(allTags, func(t tagNameHash) bool { return !isPreReleaseTag(t.Name) })
	sortTagNameHashes(releases)

	var latestTag tagNameHash
	if len(releases) > 0 {
		latestTag = releases[0]
	}

	// Get the number of commits since the latest tag.
	opts := &git.LogOptions{
		From: gR.headRef.Hash(),
	}
	cIter, err := gR.gitRepo.Log(opts)
	if err != nil {
		return "", "", tagCount, fmt.Errorf("failed to get commit log: %w", err)
	}
	defer cIter.Close()

	commitCount := 0
	ErrFoundLatestTag := fmt.Errorf("found latest tag")
	if err = cIter.ForEach(func(c *object.Commit) error {
		if c.Hash == latestTag.Hash {
			return ErrFoundLatestTag
		}
		commitCount++
		return nil
	}); err != nil && err != ErrFoundLatestTag {
		return "", "", tagCount, fmt.Errorf("failed to count commits: %w", err)
	}

	tag7 = fmt.Sprintf("%s-%d-g%s", latestTag.Name, commitCount, gR.headRef.Hash().String()[:7])
	tag0 = latestTag.Name
	gR.PreviousVersion = latestTag.Name
	gR.previousVersionHash = latestTag.Hash.String()

	return tag7, tag0, tagCount, nil
}

func (gR *GitRepo) buildChangelogHeader(title string) string {
	var header strings.Builder
	fmt.Fprintf(&header, "# %s\n\n", title)

	var versionLink, changeLink string
	previousReleasesLink := fmt.Sprintf("[Previous Releases](%s/releases)", gR.gitHubUrl)
	if gR.gitHubUrl == "" {
		versionLink = gR.ProjectVersion
		changeLink = ""
		previousReleasesLink = ""
	} else if gR.PreviousVersion != "" && gR.CurrentTag != "" {
		versionLink = fmt.Sprintf("[%s](%s/tree/%s)", gR.ProjectVersion, gR.gitHubUrl, gR.CurrentTag)
		changeLink = fmt.Sprintf("[Full Changelog](%s/compare/%s...%s)", gR.gitHubUrl, gR.PreviousVersion, gR.CurrentTag)
	} else if gR.PreviousVersion != "" && gR.CurrentTag == "" {
		versionLink = fmt.Sprintf("[%s](%s/tree/%s)", gR.ProjectVersion, gR.gitHubUrl, gR.projectHash)
		changeLink = fmt.Sprintf("[Full Changelog](%s/compare/%s...%s)", gR.gitHubUrl, gR.PreviousVersion, gR.projectHash)
	} else if gR.PreviousVersion == "" && gR.CurrentTag != "" {
		versionLink = fmt.Sprintf("[%s](%s/tree/%s)", gR.ProjectVersion, gR.gitHubUrl, gR.CurrentTag)
		changeLink = fmt.Sprintf("[Full Changelog](%s/commits/%s)", gR.gitHubUrl, gR.CurrentTag)
	} else {
		versionLink = fmt.Sprintf("[%s](%s/tree/%s)", gR.ProjectVersion, gR.gitHubUrl, gR.projectHash)
		changeLink = fmt.Sprintf("[Full Changelog](%s/commits/%s)", gR.gitHubUrl, gR.projectHash)
	}
	t := time.Unix(gR.projectTimestamp, 0).UTC()
	changelogDate := t.Format("2006-01-02")
	fmt.Fprintf(&header, "## %s (%s)\n", versionLink, changelogDate)
	fmt.Fprintf(&header, "%s %s\n\n", changeLink, previousReleasesLink)

	return header.String()
}

func (gR *GitRepo) GetChangelog(title string) (string, error) {
	commitIter, err := gR.gitRepo.Log(&git.LogOptions{
		From:  gR.headRef.Hash(),
		Order: git.LogOrderCommitterTime,
	})
	if err != nil {
		return "", fmt.Errorf("failed to get commit log: %w", err)
	}

	ErrFoundPrevVersion := fmt.Errorf("found previous version")
	var changelog strings.Builder
	changelog.WriteString(gR.buildChangelogHeader(title))
	err = commitIter.ForEach(func(c *object.Commit) error {
		if c.Hash.String() == gR.previousVersionHash {
			return ErrFoundPrevVersion
		}
		if strings.TrimSpace(c.Message) == "" {
			return nil
		}

		if strings.Contains(c.Message, "git-svn-id:") {
			return nil
		}

		if strings.Contains(c.Message, "This reverts commit") {
			return nil
		}

		normalizedMessage := strings.TrimSpace(c.Message)
		normalizedMessage = strings.ReplaceAll(normalizedMessage, "_", "\\_")
		normalizedMessage = strings.ReplaceAll(normalizedMessage, "[ci skip]", "")
		normalizedMessage = strings.ReplaceAll(normalizedMessage, "[skip ci]", "")

		fmt.Fprintf(&changelog, "- %s  \n", normalizedMessage)
		return nil
	})
	if err != nil && err != ErrFoundPrevVersion {
		return "", fmt.Errorf("failed to iterate commits: %w", err)
	}

	return changelog.String(), nil
}

func (gR *GitRepo) GetInjectionValues(stm *tokens.SimpleTokenMap) error {
	projectHash, err := gR.getProjectHash()
	if err != nil {
		return err
	}
	gR.projectHash = projectHash
	stm.Add(tokens.ProjectHash, projectHash)
	stm.Add(tokens.ProjectAbbrevHash, projectHash[:7])

	projectAuthor, err := gR.getProjectAuthor()
	if err != nil {
		return err
	}
	stm.Add(tokens.ProjectAuthor, projectAuthor)

	projectTimestamp, err := gR.getProjectTimestamp()
	if err != nil {
		return err
	}
	gR.projectTimestamp = projectTimestamp
	stm.Add(tokens.ProjectTimestamp, strconv.FormatInt(projectTimestamp, 10))
	t := time.Unix(projectTimestamp, 0).UTC()
	stm.Add(tokens.ProjectDateIso, t.Format("2006-01-02T15:04:05Z"))
	stm.Add(tokens.ProjectDateInteger, t.Format("20060102150405"))

	projectRevision, err := gR.getProjectRevision()
	if err != nil {
		return err
	}
	stm.Add(tokens.ProjectRevision, strconv.Itoa(projectRevision))

	tag7, tag0, tagCount, err := gR.getProjectTag()
	if err != nil {
		return err
	}
	stm.Add(tokens.ProjectVersion, tag7)
	if tagCount == 0 {
		gR.CurrentTag = ""
		return nil
	}
	if tag7 == tag0 {
		gR.CurrentTag = tag0
	}
	gR.ProjectVersion = tag7

	return nil
}

func (gR *GitRepo) GetFileInjectionValues(filePath string) (*tokens.SimpleTokenMap, error) {
	logger.Verbose("Getting file injection values for %s", filePath)
	stm := &tokens.SimpleTokenMap{}

	commitIter, err := gR.gitRepo.Log(&git.LogOptions{
		FileName: &filePath,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get commit log: %w", err)
	}
	defer commitIter.Close()

	// Iterate through the commits and get the first one.
	latestCommit, _ := commitIter.Next()
	// if err != nil {
	// 	return nil, fmt.Errorf("error getting latest commit for %s (%s): %w", fileName, filePath, err)
	// }
	if latestCommit == nil {
		logger.Warn("No prior commits found for %s, but file tokens were present. Using empty strings", filePath)
		stm.Add(tokens.FileAuthor, "")
		stm.Add(tokens.FileTimestamp, "")
		stm.Add(tokens.FileDateIso, "")
		stm.Add(tokens.FileDateInteger, "")
		stm.Add(tokens.FileHash, "")
		stm.Add(tokens.FileAbbrevHash, "")
		stm.Add(tokens.FileRevision, "")
		return stm, nil
	}

	stm.Add(tokens.FileAuthor, latestCommit.Author.Name)
	fileTimestamp := latestCommit.Author.When.Unix()
	stm.Add(tokens.FileTimestamp, strconv.FormatInt(fileTimestamp, 10))
	t := time.Unix(fileTimestamp, 0).UTC()
	stm.Add(tokens.FileDateIso, t.Format("2006-01-02T15:04:05Z"))
	stm.Add(tokens.FileDateInteger, t.Format("20060102150405"))

	// Get the file's hash.
	fullHash := latestCommit.Hash.String()
	stm.Add(tokens.FileHash, fullHash)

	// Get the file's abbreviated hash.
	abbrevHash := fullHash
	if len(fullHash) >= 7 {
		abbrevHash = fullHash[:7]
	}

	stm.Add(tokens.FileAbbrevHash, abbrevHash)
	stm.Add(tokens.FileRevision, abbrevHash)

	return stm, nil
}

func NewGitRepo(r *Repo) (*GitRepo, error) {
	gR := GitRepo{repo: r}

	if err := gR.openRepo(); err != nil {
		return nil, err
	}
	if err := gR.populateCommitInfo(); err != nil {
		return nil, err
	}

	ignorePatterns, err := gR.getIgnores()
	if err != nil {
		return nil, fmt.Errorf("failed to get gitignore patterns: %w", err)
	}

	gR.ignorePatterns = ignorePatterns

	return &gR, nil
}
